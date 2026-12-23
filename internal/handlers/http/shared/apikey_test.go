package shared

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestRequireAPIKeyFailsClosed(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/status", RequireAPIKey("secret"), func(ctx *gin.Context) { ctx.Status(http.StatusOK) })
	emptyKeyRouter := gin.New()
	emptyKeyRouter.GET("/status", RequireAPIKey(""), func(ctx *gin.Context) { ctx.Status(http.StatusOK) })
	for _, tc := range []struct {
		name   string
		router *gin.Engine
		key    string
		want   int
	}{
		{name: "missing key", router: router, want: http.StatusUnauthorized},
		{name: "wrong key", router: router, key: "wrong", want: http.StatusUnauthorized},
		{name: "valid key", router: router, key: "secret", want: http.StatusOK},
		{name: "empty config fails closed", router: emptyKeyRouter, key: "secret", want: http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/status", nil)
			if tc.key != "" {
				request.Header.Set("X-API-Key", tc.key)
			}
			tc.router.ServeHTTP(recorder, request)
			if recorder.Code != tc.want {
				t.Fatalf("status = %d, want %d", recorder.Code, tc.want)
			}
		})
	}
}
