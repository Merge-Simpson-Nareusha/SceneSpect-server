package handler

import (
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/domain/auth/model"
	redisdb "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/database/redis"
	authmiddleware "github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/middleware"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/security"
)

type oauthEmailRequest struct {
	OAuthSessionID string `json:"oauthSessionId" binding:"required"`
	Email          string `json:"email" binding:"required"`
}

type oauthEmailVerifyRequest struct {
	OAuthSessionID string `json:"oauthSessionId" binding:"required"`
	Code           string `json:"code" binding:"required"`
}

type oauthCompleteRequest struct {
	OAuthSessionID string          `json:"oauthSessionId" binding:"required"`
	Nickname       string          `json:"nickname"`
	Consents       []model.Consent `json:"consents" binding:"required"`
}

func (h *AuthHandler) OAuthStart(c *gin.Context) {
	authorizationURL, err := h.beginOAuth(c, model.OAuthLinkAuthorization{})
	if err != nil {
		respondError(c, statusFor(err), err)
		return
	}
	c.Redirect(http.StatusFound, authorizationURL)
}

func (h *AuthHandler) OAuthLinkStart(c *gin.Context) {
	user, ok := authmiddleware.CurrentUser(c)
	if !ok {
		response.Unauthorized(c)
		return
	}
	authorizationURL, err := h.beginOAuth(c, model.OAuthLinkAuthorization{
		UserID: user.ID, SessionID: user.SessionID, PasswordVersion: user.PasswordVersion,
	})
	if err != nil {
		respondError(c, statusFor(err), err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"authorizationUrl": authorizationURL})
}

func (h *AuthHandler) beginOAuth(c *gin.Context, link model.OAuthLinkAuthorization) (string, error) {
	provider := c.Param("provider")
	cookie := h.oauthBrowserCookie(c, provider)
	if cookie.Value == "" {
		var err error
		cookie.Value, err = security.RandomToken()
		if err != nil {
			return "", err
		}
	}
	authorizationURL, err := h.oauth.Begin(c.Request.Context(), provider, link, cookie.Value, requestIP(c), c.Request.Host)
	if err != nil {
		return "", err
	}
	http.SetCookie(c.Writer, &cookie)
	return authorizationURL, nil
}

func (h *AuthHandler) oauthBrowserCookie(c *gin.Context, provider string) http.Cookie {
	cookie := http.Cookie{
		Name:     "scenespect_oauth_browser",
		Path:     "/",
		MaxAge:   int(redisdb.OAuthStateTTL.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	}
	appleCallback := strings.EqualFold(provider, "apple")
	if h.cookieSecure || strings.HasPrefix(h.apiBaseURL, "https://") || appleCallback {
		cookie.Name = "__Host-" + cookie.Name
		cookie.Secure = true
		if appleCallback {
			// Apple returns from a cross-site POST, which excludes Lax cookies.
			cookie.Name += "_apple"
			cookie.SameSite = http.SameSiteNoneMode
		}
	}
	if value, err := c.Cookie(cookie.Name); err == nil {
		if decoded, err := base64.RawURLEncoding.Strict().DecodeString(value); err == nil && len(decoded) == 32 {
			cookie.Value = value
		}
	}
	return cookie
}

func (h *AuthHandler) OAuthCallback(c *gin.Context) {
	h.oauthCallback(c, strings.ToLower(c.Param("provider")))
}

func (h *AuthHandler) AppleOAuthCallback(c *gin.Context) {
	h.oauthCallback(c, "apple")
}

func (h *AuthHandler) oauthCallback(c *gin.Context, provider string) {
	if c.Request.Method == http.MethodPost {
		if err := c.Request.ParseForm(); err != nil {
			response.RespondError(c, http.StatusBadRequest, model.ErrInvalid)
			return
		}
	}
	if c.Request.FormValue("error") != "" {
		c.Redirect(http.StatusSeeOther, h.webOrigin+"/oauth/error?provider="+url.QueryEscape(provider)+"&reason=denied")
		return
	}
	browserCookie := h.oauthBrowserCookie(c, provider)
	browserBinding := browserCookie.Value
	if browserBinding == "" {
		c.Redirect(http.StatusSeeOther, h.webOrigin+"/oauth/error?provider="+url.QueryEscape(provider)+"&reason=invalid_response")
		return
	}
	result, err := h.oauth.Callback(c.Request.Context(), provider, c.Request.FormValue("code"), c.Request.FormValue("state"), browserBinding)
	if err != nil {
		if statusFor(err) >= http.StatusInternalServerError {
			respondError(c, statusFor(err), err)
			return
		}
		c.Redirect(http.StatusSeeOther, h.webOrigin+"/oauth/error?provider="+url.QueryEscape(provider)+"&reason=invalid_response")
		return
	}
	if result.Tokens != nil {
		h.setRefreshCookie(c, result.Tokens.RefreshToken, result.Tokens.RefreshExpiresAt)
	}
	if result.Tokens != nil || result.Linked {
		c.Redirect(http.StatusSeeOther, h.webOrigin+"/oauth/callback?provider="+url.QueryEscape(provider))
		return
	}
	// URL에는 가입 식별자만 두고 자격 증명은 발급 브라우저의 HttpOnly 쿠키에 유지합니다.
	browserCookie.MaxAge = int(redisdb.OAuthSignupTTL.Seconds())
	http.SetCookie(c.Writer, &browserCookie)
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	query := url.Values{}
	query.Set("oauthSessionId", result.SignupSessionID)
	query.Set("emailRequired", map[bool]string{true: "true", false: "false"}[result.EmailRequired])
	c.Redirect(http.StatusSeeOther, h.webOrigin+"/oauth/complete?"+query.Encode())
}

func (h *AuthHandler) oauthSignupCookies(c *gin.Context) model.OAuthBrowserBindings {
	return model.OAuthBrowserBindings{
		Default: h.oauthBrowserCookie(c, "").Value,
		Apple:   h.oauthBrowserCookie(c, "apple").Value,
	}
}

func (h *AuthHandler) OAuthEmailSend(c *gin.Context) {
	var request oauthEmailRequest
	if !response.BindJSON(c, &request) {
		return
	}
	result, err := h.oauth.StartEmailVerification(c.Request.Context(), request.OAuthSessionID, request.Email, requestIP(c), h.oauthSignupCookies(c))
	if err != nil {
		respondError(c, statusFor(err), err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"expiresIn": result.ExpiresIn, "resendAfter": result.ResendAfter})
}

func (h *AuthHandler) OAuthEmailVerify(c *gin.Context) {
	var request oauthEmailVerifyRequest
	if !response.BindJSON(c, &request) {
		return
	}
	if err := h.oauth.VerifyEmail(c.Request.Context(), request.OAuthSessionID, request.Code, h.oauthSignupCookies(c)); err != nil {
		respondError(c, statusFor(err), err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"verified": true})
}

func (h *AuthHandler) OAuthComplete(c *gin.Context) {
	var request oauthCompleteRequest
	if !response.BindJSON(c, &request) {
		return
	}
	tokens, err := h.oauth.CompleteSignup(c.Request.Context(), request.OAuthSessionID, request.Nickname, request.Consents, h.oauthSignupCookies(c))
	if err != nil {
		// 가입 세션에서 소유 확인을 마친 후에만 충돌 종류를 알려 줍니다.
		switch {
		case errors.Is(err, model.ErrOAuthEmailInUse):
			c.JSON(http.StatusConflict, gin.H{"code": "OAUTH_EMAIL_IN_USE", "error": "기존 계정으로 로그인한 뒤 소셜 계정을 연결해 주세요."})
		case errors.Is(err, model.ErrOAuthAlreadyLinked):
			c.JSON(http.StatusConflict, gin.H{"code": "OAUTH_ALREADY_LINKED", "error": "이미 연결된 소셜 계정입니다. 소셜 로그인을 다시 시작해 주세요."})
		default:
			respondError(c, statusFor(err), err)
		}
		return
	}
	h.setRefreshCookie(c, tokens.RefreshToken, tokens.RefreshExpiresAt)
	c.JSON(http.StatusCreated, gin.H{"accessToken": tokens.AccessToken, "tokenType": tokens.TokenType, "expiresIn": tokens.ExpiresIn, "user": tokens.User})
}
