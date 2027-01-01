package middleware

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"bsip-backend/internal/repository"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
)

const (
	AuthBSUIDCtxKey    = "auth_bsu_id"
	AuthBSUNameCtxKey  = "auth_bsu_name"
	AuthBSUEmailCtxKey = "auth_bsu_email"
)

// JWTAuth mirrors App\Filters\JwtFilter:
// verifies Authorization Bearer HS256 JWT, checks m_bsu.is_active == 1,
// and enforces single-device lock via constant-time compare against m_bsu.token.
func JWTAuth(jwtSecret string, bsuRepo repository.BSUAuthRepository) gin.HandlerFunc {
	return func(c *gin.Context) {
		authHeader := c.GetHeader("Authorization")
		parts := strings.Fields(authHeader)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") || jwtSecret == "" {
			c.Set("etos.authFailure", "invalid_token")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status":  401,
				"error":   "Unauthorized",
				"message": "Token tidak valid atau sudah kadaluarsa.",
			})
			return
		}
		tokenStr := parts[1]

		parsed, err := jwt.Parse(tokenStr, func(t *jwt.Token) (any, error) {
			if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok || t.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
			}
			return []byte(jwtSecret), nil
		})
		if err != nil || !parsed.Valid {
			c.Set("etos.authFailure", "invalid_token")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status":  401,
				"error":   "Unauthorized",
				"message": "Token tidak valid atau sudah kadaluarsa.",
			})
			return
		}

		claims, ok := parsed.Claims.(jwt.MapClaims)
		if !ok {
			c.Set("etos.authFailure", "invalid_token")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status":  401,
				"error":   "Unauthorized",
				"message": "Token tidak valid atau sudah kadaluarsa.",
			})
			return
		}

		bsuID, ok := extractBSUIDFromClaims(claims)
		if !ok || bsuID <= 0 {
			c.Set("etos.authFailure", "invalid_token")
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status":  401,
				"error":   "Unauthorized",
				"message": "Token tidak valid atau sudah kadaluarsa.",
			})
			return
		}

		userInDB, err := bsuRepo.FindByID(c.Request.Context(), bsuID)
		if err != nil || userInDB == nil || userInDB.IsActive != 1 {
			c.Set("etos.authFailure", "inactive_account")
			c.Set("enduser.id", strconv.FormatInt(bsuID, 10))
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status":  401,
				"error":   "Account Inactive",
				"message": "Akun BSU Anda telah dinonaktifkan. Silakan hubungi admin.",
			})
			return
		}

		if userInDB.Token == nil || *userInDB.Token == "" ||
			len(*userInDB.Token) != len(tokenStr) ||
			subtle.ConstantTimeCompare([]byte(*userInDB.Token), []byte(tokenStr)) != 1 {
			c.Set("etos.authFailure", "token_mismatch")
			c.Set("enduser.id", strconv.FormatInt(bsuID, 10))
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status":  401,
				"error":   "Logged Out",
				"message": "Akun Anda telah login di perangkat lain. Silakan login kembali.",
			})
			return
		}

		c.Set(AuthBSUIDCtxKey, bsuID)
		c.Set(AuthBSUNameCtxKey, userInDB.NamaBSU)
		c.Set(AuthBSUEmailCtxKey, userInDB.EmailBSU)
		c.Set("enduser.id", strconv.FormatInt(bsuID, 10))
		c.Next()
	}
}

func GetAuthBSUID(c *gin.Context) (int64, bool) {
	v, ok := c.Get(AuthBSUIDCtxKey)
	if !ok {
		return 0, false
	}
	id, ok := v.(int64)
	return id, ok && id > 0
}

func GetAuthBSUIdentity(c *gin.Context) (id int64, name string, email string, ok bool) {
	id, ok = GetAuthBSUID(c)
	if !ok {
		return 0, "", "", false
	}
	if v, exists := c.Get(AuthBSUNameCtxKey); exists {
		name, _ = v.(string)
	}
	if v, exists := c.Get(AuthBSUEmailCtxKey); exists {
		email, _ = v.(string)
	}
	return id, name, email, true
}

func extractBSUIDFromClaims(claims jwt.MapClaims) (int64, bool) {
	dataRaw, ok := claims["data"]
	if !ok {
		return 0, false
	}
	dataMap, ok := dataRaw.(map[string]any)
	if !ok {
		return 0, false
	}
	switch v := dataMap["id"].(type) {
	case float64:
		return int64(v), true
	case int64:
		return v, true
	case string:
		id, err := strconv.ParseInt(v, 10, 64)
		return id, err == nil
	default:
		return 0, false
	}
}
