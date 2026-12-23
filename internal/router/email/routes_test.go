package email

import (
	"testing"

	"service-sender/internal/testutil/routertest"
)

func TestRoutes(t *testing.T) {
	d := routertest.NewDeps(t, nil)
	engine := routertest.Mount(t, Register, d)
	want := []string{
		"POST /api/email/send",
		"POST /api/email/otp",
		"POST /api/email/password-reset",
	}
	routes := routertest.RouteSet(engine)
	if len(routes) != len(want) {
		t.Fatalf("routes = %v, want %v", routertest.SortedKeys(routes), want)
	}
	for _, route := range want {
		if !routes[route] {
			t.Errorf("routes = %v, missing %s", routertest.SortedKeys(routes), route)
		}
	}
}
