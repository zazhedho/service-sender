package message

import (
	"testing"

	"service-sender/internal/testutil/routertest"
)

func TestRoutes(t *testing.T) {
	d := routertest.NewDeps(t, nil)
	engine := routertest.Mount(t, Register, d)
	if !routertest.RouteSet(engine)["GET /api/messages/:job_id"] {
		t.Fatalf("routes = %v, want GET /api/messages/:job_id", routertest.SortedKeys(routertest.RouteSet(engine)))
	}
}
