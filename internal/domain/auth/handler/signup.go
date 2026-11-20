package handler

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Merge-Simpson-Nareusha/SceneSpect-server/internal/global/response"
)

// # 가입 약관 조회 요청 처리 기능
func (h *AuthHandler) SignupTerms(c *gin.Context) {
	terms, err := h.service.Terms(c.Request.Context())
	if err != nil {
		respondError(c, http.StatusInternalServerError, err)
		return
	}
	for i := range terms {
		terms[i].Content = termContentAsPlainText(terms[i].Content)
	}
	c.JSON(http.StatusOK, gin.H{"terms": terms})
}

// termContentAsPlainText removes the Markdown syntax used in stored terms so
// clients that display content as plain text do not expose formatting markers.
func termContentAsPlainText(content string) string {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		line = strings.TrimSpace(line)

		headingLength := 0
		for headingLength < len(line) && line[headingLength] == '#' {
			headingLength++
		}
		if headingLength > 0 && headingLength <= 6 && headingLength < len(line) && line[headingLength] == ' ' {
			line = strings.TrimSpace(line[headingLength+1:])
		}

		if strings.HasPrefix(line, "- ") {
			line = "• " + strings.TrimPrefix(line, "- ")
		}
		line = strings.ReplaceAll(line, "**", "")
		line = strings.ReplaceAll(line, "__", "")
		lines[i] = line
	}

	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// # 가입 시작 요청 처리 기능
func (h *AuthHandler) SignupStart(c *gin.Context) {
	var request signupStartRequest
	if !response.BindJSON(c, &request) {
		return
	}
	result, err := h.service.StartSignup(c.Request.Context(), request.Email, requestIP(c))
	if err != nil {
		respondError(c, statusFor(err), err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"signupSessionId": result.SignupSessionID,
		"email":           result.Email,
		"nickname":        result.Nickname,
		"expiresIn":       result.ExpiresIn,
	})
}

// SignupEmailUpdate changes the address of a signup that has not verified its email yet
// (before or after the password is saved).
func (h *AuthHandler) SignupEmailUpdate(c *gin.Context) {
	var request signupEmailUpdateRequest
	if !response.BindJSON(c, &request) {
		return
	}
	result, err := h.service.UpdateSignupEmail(c.Request.Context(), request.SignupSessionID, request.Email, requestIP(c))
	if err != nil {
		respondError(c, statusFor(err), err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"signupSessionId": result.SignupSessionID,
		"email":           result.Email,
		"nickname":        result.Nickname,
	})
}

// # 가입 비밀번호 설정 요청 처리 기능
func (h *AuthHandler) SignupPassword(c *gin.Context) {
	var request passwordRequest
	if !response.BindJSON(c, &request) {
		return
	}
	if err := h.service.SetSignupPassword(c.Request.Context(), request.SignupSessionID, request.Password, request.PasswordConfirmation, requestIP(c)); err != nil {
		respondError(c, statusFor(err), err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"next": "email_verification"})
}

// # 이메일 인증 코드 발송 요청 처리 기능
func (h *AuthHandler) SignupEmailSend(c *gin.Context) {
	var request sessionRequest
	if !response.BindJSON(c, &request) {
		return
	}
	result, err := h.service.SendSignupCode(c.Request.Context(), request.SignupSessionID, requestIP(c))
	if err != nil {
		respondError(c, statusFor(err), err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"expiresIn": result.ExpiresIn, "resendAfter": result.ResendAfter})
}

// # 이메일 인증 코드 확인 요청 처리 기능
func (h *AuthHandler) SignupEmailVerify(c *gin.Context) {
	var request verifyRequest
	if !response.BindJSON(c, &request) {
		return
	}
	if err := h.service.VerifySignupCode(c.Request.Context(), request.SignupSessionID, request.Code); err != nil {
		respondError(c, statusFor(err), err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"verified": true, "next": "terms"})
}

// # 회원가입 완료 요청 처리 기능
func (h *AuthHandler) SignupComplete(c *gin.Context) {
	var request consentRequest
	if !response.BindJSON(c, &request) {
		return
	}
	tokens, err := h.service.CompleteSignup(c.Request.Context(), request.SignupSessionID, request.Consents)
	if err != nil {
		respondError(c, statusFor(err), err)
		return
	}
	h.setRefreshCookie(c, tokens.RefreshToken, tokens.RefreshExpiresAt)
	c.JSON(http.StatusCreated, gin.H{
		"accessToken": tokens.AccessToken,
		"tokenType":   tokens.TokenType,
		"expiresIn":   tokens.ExpiresIn,
		"user":        tokens.User,
	})
}
