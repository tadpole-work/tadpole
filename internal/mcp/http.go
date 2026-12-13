package mcp

import (
	"crypto/subtle"
	"net/http"
	"strings"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

func HTTPHandler(server *sdk.Server, token string) http.Handler {
	inner := http.NewCrossOriginProtection().Handler(
		sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil))
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(strings.TrimSpace(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="tadpole"`)
			http.Error(w, "missing or wrong bearer token; it is in ~/.tadpole/mcp-token", http.StatusUnauthorized)
			return
		}
		inner.ServeHTTP(w, r)
	})
}
