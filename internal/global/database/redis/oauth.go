package redis

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

const (
	OAuthStateTTL     = 10 * time.Minute
	OAuthSignupTTL    = 20 * time.Minute
	oauthStartsPerIP  = 20
	oauthStartWindow  = time.Minute
	oauthPendingLimit = 2048
	oauthStateIndex   = "oauth:pending-states"
)

type OAuthState struct {
	Provider           string `json:"provider"`
	CallbackURL        string `json:"callbackUrl,omitempty"`
	Verifier           string `json:"verifier"`
	Nonce              string `json:"nonce"`
	UserID             string `json:"userId,omitempty"`
	SessionID          string `json:"sessionId,omitempty"`
	PasswordVersion    int64  `json:"passwordVersion,omitempty"`
	BrowserBindingHash string `json:"browserBindingHash"`
}

type OAuthSignup struct {
	Provider           string `json:"provider"`
	Subject            string `json:"subject"`
	Email              string `json:"email"`
	EmailVerified      bool   `json:"emailVerified"`
	Nickname           string `json:"nickname"`
	AvatarURL          string `json:"avatarUrl"`
	SignupSessionID    string `json:"signupSessionId,omitempty"`
	BrowserBindingHash string `json:"browserBindingHash"`
}

// Redis가 상태 저장과 IP·전체 한도를 한 번에 적용해 여러 서버에서도 같은 한도를 사용합니다.
var saveOAuthState = goredis.NewScript(`
local time = redis.call('TIME')
local now = tonumber(time[1]) * 1000 + math.floor(tonumber(time[2]) / 1000)
redis.call('ZREMRANGEBYSCORE', KEYS[2], '-inf', now)
if redis.call('ZCARD', KEYS[2]) >= tonumber(ARGV[5]) then return 0 end
if tonumber(redis.call('GET', KEYS[3]) or '0') >= tonumber(ARGV[3]) then return 0 end
if not redis.call('SET', KEYS[1], ARGV[1], 'PX', ARGV[2], 'NX') then return 0 end
redis.call('ZADD', KEYS[2], now + tonumber(ARGV[2]), KEYS[1])
redis.call('PEXPIRE', KEYS[2], ARGV[2])
if redis.call('INCR', KEYS[3]) == 1 then redis.call('PEXPIRE', KEYS[3], ARGV[4]) end
return 1`)

func (e Ephemeral) SaveOAuthState(ctx context.Context, state, requestIP string, value OAuthState) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	keys := []string{oauthStateKey(state), oauthStateIndex, "oauth:start-ip:" + security.TokenHash(requestIP)}
	saved, err := saveOAuthState.Run(ctx, e.Client, keys, encoded, OAuthStateTTL.Milliseconds(),
		oauthStartsPerIP, oauthStartWindow.Milliseconds(), oauthPendingLimit).Int()
	if err != nil {
		return err
	}
	if saved != 1 {
		return response.ErrRateLimit
	}
	return nil
}

// Check the browser and provider before consuming state so a mismatched callback
// cannot invalidate the original browser's pending transaction.
var consumeOAuthState = goredis.NewScript(`
local encoded = redis.call('GET', KEYS[1])
if not encoded then return false end
local ok, state = pcall(cjson.decode, encoded)
if not ok or type(state) ~= 'table' or state.provider ~= ARGV[1] or state.browserBindingHash ~= ARGV[2] then
  return false
end
redis.call('DEL', KEYS[1])
redis.call('ZREM', KEYS[2], KEYS[1])
return encoded`)

func (e Ephemeral) ConsumeOAuthState(ctx context.Context, state, provider, browserBindingHash string) (OAuthState, error) {
	encoded, err := consumeOAuthState.Run(ctx, e.Client, []string{oauthStateKey(state), oauthStateIndex}, provider, browserBindingHash).Text()
	if errors.Is(err, goredis.Nil) {
		return OAuthState{}, response.ErrState
	}
	if err != nil {
		return OAuthState{}, err
	}
	var value OAuthState
	if err = json.Unmarshal([]byte(encoded), &value); err != nil {
		return OAuthState{}, response.ErrState
	}
	return value, nil
}

func (e Ephemeral) SaveOAuthSignup(ctx context.Context, session string, value OAuthSignup) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return e.Client.Set(ctx, oauthSignupKey(session), encoded, OAuthSignupTTL).Err()
}

func (e Ephemeral) UpdateOAuthSignup(ctx context.Context, session string, value OAuthSignup) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return err
	}
	err = e.Client.SetArgs(ctx, oauthSignupKey(session), encoded, goredis.SetArgs{Mode: "XX", KeepTTL: true}).Err()
	if errors.Is(err, goredis.Nil) {
		return response.ErrState
	}
	return err
}

func (e Ephemeral) OAuthSignup(ctx context.Context, session string) (OAuthSignup, error) {
	encoded, err := e.Client.Get(ctx, oauthSignupKey(session)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return OAuthSignup{}, response.ErrState
	}
	if err != nil {
		return OAuthSignup{}, err
	}
	var value OAuthSignup
	if err = json.Unmarshal(encoded, &value); err != nil {
		return OAuthSignup{}, response.ErrState
	}
	return value, nil
}

func (e Ephemeral) DeleteOAuthSignup(ctx context.Context, session string) error {
	return e.Client.Del(ctx, oauthSignupKey(session)).Err()
}

func oauthStateKey(state string) string    { return "oauth:state:" + security.TokenHash(state) }
func oauthSignupKey(session string) string { return "oauth:signup:" + security.TokenHash(session) }
