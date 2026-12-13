package session

import (
	"net/http"

	"github.com/gin-contrib/sessions"
	"github.com/gin-gonic/gin"
)

const userIdKey = "user_id"

func SetUserId(c *gin.Context, userId string) error {
	s := sessions.Default(c)
	s.Set(userIdKey, userId)
	return s.Save()
}

func UserId(c *gin.Context) (string, bool) {
	val := sessions.Default(c).Get(userIdKey)
	userId, ok := val.(string)
	return userId, ok && len(userId) != 0
}

// Clear should be true in production via https
func Clear(c *gin.Context, secure bool) error {
	session := sessions.Default(c)

	session.Clear()

	session.Options(sessions.Options{
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})

	return session.Save()
}
