package redis

import (
	"context"

	goredis "github.com/redis/go-redis/v9"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

// 미완료 가입은 영속 회원이 아닙니다. Redis TTL로 생성 시점부터 30분 후 자동 제거해
// 중간에 이탈한 이메일과 해시의 보관 시간을 제한합니다. 다음 단계로 이동해도 이 TTL은 연장하지 않습니다.
// Lua에서는 KEYS[1]에 가입 정보를 만들고 ARGV[1..3]에 이메일·기본 닉네임·밀리초 TTL을 받습니다.
var createSignup = goredis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then return 0 end
redis.call('HSET', KEYS[1], 'email', ARGV[1], 'nickname', ARGV[2], 'stage', 'email', 'attempts', 0)
redis.call('PEXPIRE', KEYS[1], ARGV[3])
return 1`)

// # 가입 세션 생성 기능
func (e Ephemeral) CreateSignup(ctx context.Context, id, email, nickname string) error {
	n, err := createSignup.Run(ctx, e.Client, []string{signupKey(id)}, email, nickname, SignupTTL.Milliseconds()).Int()
	if err != nil {
		return err
	}
	if n != 1 {
		return response.ErrState
	}
	return nil
}

var setPassword = goredis.NewScript(`
if redis.call('HGET', KEYS[1], 'stage') ~= 'email' then return 0 end
redis.call('HSET', KEYS[1], 'password_hash', ARGV[1], 'stage', 'password')
return 1`)

// # 가입 비밀번호 저장 기능
func (e Ephemeral) SetPassword(ctx context.Context, id, hash string) error {
	n, err := setPassword.Run(ctx, e.Client, []string{signupKey(id)}, hash).Int()
	if err != nil {
		return err
	}
	if n != 1 {
		return response.ErrState
	}
	return nil
}

// 이메일 인증 전(email: 비밀번호 저장 전, password: 비밀번호 저장 후)에만 이메일을 바꿀 수 있습니다.
// 세션이 없거나(만료) verified 단계면 0을 반환합니다. 단계 확인·이전 인증 코드 폐기·이메일 변경을
// 한 Lua 실행에서 처리해, 동시에 들어온 인증 요청이 이전 이메일의 코드로 성공할 수 없습니다.
// HSET은 키의 TTL을 바꾸지 않으므로 가입 세션 만료 시각은 연장되지 않습니다.
var changeSignupEmail = goredis.NewScript(`
local stage = redis.call('HGET', KEYS[1], 'stage')
if stage == 'password' then
  if redis.call('HGET', KEYS[1], 'password_hash') == false then return 0 end
elseif stage ~= 'email' then
  return 0
end
redis.call('DEL', KEYS[2])
redis.call('HSET', KEYS[1], 'email', ARGV[1], 'nickname', ARGV[2], 'attempts', 0)
return 1`)

// ChangeSignupEmail updates the address and invalidates the previous address's code
// in one Redis operation so a concurrent verification cannot validate stale data.
func (e Ephemeral) ChangeSignupEmail(ctx context.Context, id, email, nickname string) error {
	n, err := changeSignupEmail.Run(ctx, e.Client, []string{signupKey(id), verifyKey(id)}, email, nickname).Int()
	if err != nil {
		return err
	}
	if n != 1 {
		return response.ErrState
	}
	return nil
}

// # 가입 세션 조회 기능
func (e Ephemeral) Signup(ctx context.Context, id, stage string) (SignupData, error) {
	values, err := e.Client.HGetAll(ctx, signupKey(id)).Result()
	if err != nil {
		return SignupData{}, err
	}
	if values["stage"] != stage {
		return SignupData{}, response.ErrState
	}
	if (stage == "password" || stage == "verified") && values["password_hash"] == "" {
		return SignupData{}, response.ErrState
	}
	return SignupData{Email: values["email"], Nickname: values["nickname"], PasswordHash: values["password_hash"]}, nil
}

// # 이메일 인증 전 가입 세션 조회 기능
//
// 이메일 수정은 비밀번호 저장 전(email)과 저장 후 인증 전(password) 모두 허용하므로 두 단계 중
// 하나면 반환합니다. 실제 변경 가능 여부는 ChangeSignupEmail의 Lua가 원자적으로 다시 확인합니다.
func (e Ephemeral) UnverifiedSignup(ctx context.Context, id string) (SignupData, error) {
	values, err := e.Client.HGetAll(ctx, signupKey(id)).Result()
	if err != nil {
		return SignupData{}, err
	}
	switch values["stage"] {
	case "email":
	case "password":
		if values["password_hash"] == "" {
			return SignupData{}, response.ErrState
		}
	default:
		return SignupData{}, response.ErrState
	}
	return SignupData{Email: values["email"], Nickname: values["nickname"], PasswordHash: values["password_hash"]}, nil
}

// # 가입 세션 삭제 기능
func (e Ephemeral) DeleteSignup(ctx context.Context, id string) error {
	return e.Client.Del(ctx, signupKey(id), verifyKey(id)).Err()
}
