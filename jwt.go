package main

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type Claims struct {
	UserID int64  `json:"user_id"`
	Role   string `json:"role"`
	jwt.RegisteredClaims
}

// ParseToken парсит и валидирует JWT токен
func ParseToken(tokenString string, secret string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(secret), nil
	})
	if err != nil {
		return nil, err
	}
	if claims, ok := token.Claims.(*Claims); ok && token.Valid {
		return claims, nil
	}
	return nil, errors.New("invalid token")
}

// JWTMiddleware создает middleware для проверки JWT токенов
func JWTMiddleware(config *Config) func(http.HandlerFunc) http.HandlerFunc {
	return func(next http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			// Получаем токен из заголовка Authorization
			authHeader := r.Header.Get("Authorization")
			if !strings.HasPrefix(authHeader, "Bearer ") {
				http.Error(w, "Unauthorized: Bearer token required", http.StatusUnauthorized)
				return
			}

			token := strings.TrimPrefix(authHeader, "Bearer ")
			if token == "" {
				http.Error(w, "Unauthorized: empty token", http.StatusUnauthorized)
				return
			}

			// Парсим и валидируем токен
			claims, err := ParseToken(token, config.JWTSecret)
			if err != nil {
				if config.EnableLogging {
					log.Printf("JWT validation failed: %v", err)
				}
				http.Error(w, "Unauthorized: invalid token", http.StatusUnauthorized)
				return
			}

			// Проверяем срок действия токена
			if claims.ExpiresAt != nil && time.Now().After(claims.ExpiresAt.Time) {
				http.Error(w, "Unauthorized: token expired", http.StatusUnauthorized)
				return
			}

			if config.EnableLogging {
				log.Printf("JWT validated for user %d with role %s", claims.UserID, claims.Role)
			}

			// Добавляем информацию о пользователе в контекст (можно использовать в обработчиках)
			r.Header.Set("X-User-ID", fmt.Sprintf("%d", claims.UserID))
			r.Header.Set("X-User-Role", claims.Role)

			// Передаем управление следующему обработчику
			next.ServeHTTP(w, r)
		}
	}
}