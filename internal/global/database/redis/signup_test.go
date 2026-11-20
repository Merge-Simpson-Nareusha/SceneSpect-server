package redis

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

// testEphemeral은 TEST_REDIS_URL이 있을 때만 실제 Redis로 Lua 스크립트를 검증합니다.
// 예: docker run --rm -d -p 6390:6379 redis:7-alpine 후 TEST_REDIS_URL=redis://127.0.0.1:6390/15
func testEphemeral(t *testing.T) Ephemeral {
	t.Helper()
	url := os.Getenv("TEST_REDIS_URL")
	if url == "" {
		t.Skip("TEST_REDIS_URL is not set")
	}
	client, err := NewRedis(context.Background(), url)
	if err != nil {
		t.Fatalf("connect redis: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return Ephemeral{Client: client}
}

func newTestSignup(t *testing.T, e Ephemeral) string {
	t.Helper()
	id := uuid.NewString()
	if err := e.CreateSignup(context.Background(), id, "old@example.dev", "old"); err != nil {
		t.Fatalf("CreateSignup: %v", err)
	}
	t.Cleanup(func() { _ = e.DeleteSignup(context.Background(), id) })
	return id
}

// 회귀: signup/start 직후(stage=email)의 이메일 수정이 ErrState(410)가 되던 문제.
// 이전 인증 코드는 지워지고, 세션 TTL은 연장되지 않아야 합니다.
func TestChangeSignupEmailBeforeAndAfterPassword(t *testing.T) {
	e := testEphemeral(t)
	ctx := context.Background()
	for _, withPassword := range []bool{false, true} {
		id := newTestSignup(t, e)
		if withPassword {
			if err := e.SetPassword(ctx, id, "hash"); err != nil {
				t.Fatalf("SetPassword: %v", err)
			}
		}
		// 세션 TTL을 줄여 두고, 이메일 변경이 이를 30분으로 되돌리지 않는지 확인합니다.
		if err := e.Client.PExpire(ctx, signupKey(id), time.Minute).Err(); err != nil {
			t.Fatalf("PExpire: %v", err)
		}
		if err := e.Client.Set(ctx, verifyKey(id), "old-code", time.Minute).Err(); err != nil {
			t.Fatalf("Set verify code: %v", err)
		}
		if _, err := e.UnverifiedSignup(ctx, id); err != nil {
			t.Fatalf("withPassword=%v: UnverifiedSignup: %v", withPassword, err)
		}

		if err := e.ChangeSignupEmail(ctx, id, "new@example.dev", "new"); err != nil {
			t.Fatalf("withPassword=%v: ChangeSignupEmail: %v", withPassword, err)
		}
		values := e.Client.HGetAll(ctx, signupKey(id)).Val()
		if values["email"] != "new@example.dev" || values["nickname"] != "new" || values["attempts"] != "0" {
			t.Fatalf("withPassword=%v: session = %v", withPassword, values)
		}
		wantStage := "email"
		if withPassword {
			wantStage = "password"
		}
		if values["stage"] != wantStage {
			t.Fatalf("withPassword=%v: stage = %q, want %q", withPassword, values["stage"], wantStage)
		}
		if n := e.Client.Exists(ctx, verifyKey(id)).Val(); n != 0 {
			t.Fatalf("withPassword=%v: previous verification code was not removed", withPassword)
		}
		if ttl := e.Client.PTTL(ctx, signupKey(id)).Val(); ttl <= 0 || ttl > time.Minute {
			t.Fatalf("withPassword=%v: session TTL = %v, want unchanged (<= 1m)", withPassword, ttl)
		}
	}
}

func TestChangeSignupEmailRejectsVerifiedOrExpiredSession(t *testing.T) {
	e := testEphemeral(t)
	ctx := context.Background()

	verified := newTestSignup(t, e)
	if err := e.Client.HSet(ctx, signupKey(verified), "stage", "verified", "password_hash", "hash").Err(); err != nil {
		t.Fatalf("HSet: %v", err)
	}
	if _, err := e.UnverifiedSignup(ctx, verified); !errors.Is(err, response.ErrState) {
		t.Fatalf("UnverifiedSignup(verified) error = %v, want ErrState", err)
	}
	if err := e.ChangeSignupEmail(ctx, verified, "new@example.dev", "new"); !errors.Is(err, response.ErrState) {
		t.Fatalf("ChangeSignupEmail(verified) error = %v, want ErrState", err)
	}
	if email := e.Client.HGet(ctx, signupKey(verified), "email").Val(); email != "old@example.dev" {
		t.Fatalf("verified session email changed to %q", email)
	}

	expired := uuid.NewString()
	if _, err := e.UnverifiedSignup(ctx, expired); !errors.Is(err, response.ErrState) {
		t.Fatalf("UnverifiedSignup(expired) error = %v, want ErrState", err)
	}
	if err := e.ChangeSignupEmail(ctx, expired, "new@example.dev", "new"); !errors.Is(err, response.ErrState) {
		t.Fatalf("ChangeSignupEmail(expired) error = %v, want ErrState", err)
	}
	if n := e.Client.Exists(ctx, signupKey(expired)).Val(); n != 0 {
		t.Fatal("expired session was recreated without TTL")
	}
}

func TestSignupCodeMustMatchCurrentEmail(t *testing.T) {
	e := testEphemeral(t)
	ctx := context.Background()
	id := newTestSignup(t, e)
	if err := e.SetPassword(ctx, id, "hash"); err != nil {
		t.Fatal(err)
	}
	email := id + "@example.test"
	if err := e.ChangeSignupEmail(ctx, id, email, "new"); err != nil {
		t.Fatal(err)
	}
	if err := e.SaveCode(ctx, id, "old@example.dev", "old-code"); !errors.Is(err, response.ErrState) {
		t.Fatalf("SaveCode for previous address = %v, want ErrState", err)
	}
	if err := e.Client.Set(ctx, verifyKey(id), "legacy-code", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err := e.VerifyCode(ctx, id, "legacy-code"); !errors.Is(err, response.ErrCode) {
		t.Fatalf("VerifyCode for an unbound code = %v, want ErrCode", err)
	}
	if err := e.SaveCode(ctx, id, email, "current-code"); err != nil {
		t.Fatal(err)
	}
	if err := e.VerifyCode(ctx, id, "current-code"); err != nil {
		t.Fatal(err)
	}
	if data, err := e.Signup(ctx, id, "verified"); err != nil || data.Email != email {
		t.Fatalf("verified signup = %+v, %v", data, err)
	}
}
