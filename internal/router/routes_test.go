package router

import (
	"sort"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"service-sender/internal/router/module"
	"service-sender/internal/testutil/routertest"
)

func routeOwners(t *testing.T, d module.Deps) (map[string]string, []string) {
	t.Helper()
	owners := map[string]string{}
	var duplicates []string
	add := func(owner string, routes map[string]bool) {
		for route := range routes {
			if previous, exists := owners[route]; exists {
				duplicates = append(duplicates, route+" ("+previous+" and "+owner+")")
				continue
			}
			owners[route] = owner
		}
	}
	probes := gin.New()
	registerHealth(probes, d)
	add("health", routertest.RouteSet(probes))
	for _, entry := range modules {
		engine := routertest.Mount(t, entry.Register, d)
		add(entry.Name, routertest.RouteSet(engine))
	}
	sort.Strings(duplicates)
	return owners, duplicates
}

func TestRouteTable(t *testing.T) {
	d := routertest.NewDeps(t, nil)
	engine, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	want, duplicates := routeOwners(t, d)
	for _, duplicate := range duplicates {
		t.Errorf("route mounted twice: %s", duplicate)
	}
	all := routertest.RouteSet(engine)
	for route, owner := range want {
		if !all[route] {
			t.Errorf("%s route %s is missing", owner, route)
		}
	}
	for route := range all {
		if _, exists := want[route]; !exists {
			t.Errorf("route %s is not mounted by health or modules", route)
		}
	}
}

func TestToolsNotRegisteredWhenMCPDisabled(t *testing.T) {
	d := routertest.NewDeps(t, nil)
	if d.MCP != nil {
		t.Fatal("MCP dependency is non-nil while MCP is disabled")
	}
	if _, err := New(d); err != nil {
		t.Fatalf("New router without MCP = %v", err)
	}
}

func TestModulesAreAlphabeticalAndUnique(t *testing.T) {
	seen := make(map[string]bool, len(modules))
	for i, entry := range modules {
		if seen[entry.Name] {
			t.Errorf("duplicate module %q", entry.Name)
		}
		seen[entry.Name] = true
		if i > 0 && modules[i-1].Name > entry.Name {
			t.Errorf("modules are not alphabetical: %q before %q", modules[i-1].Name, entry.Name)
		}
	}
}

func TestRouteOwnersDetectsADuplicateModuleRoute(t *testing.T) {
	d := routertest.NewDeps(t, nil)
	saved := modules
	t.Cleanup(func() { modules = saved })
	register := func(r gin.IRouter, _ module.Deps) error {
		r.GET("/duplicate", func(*gin.Context) {})
		return nil
	}
	modules = []module.Entry{{Name: "first", Register: register}, {Name: "second", Register: register}}
	_, duplicates := routeOwners(t, d)
	if len(duplicates) != 1 || !strings.Contains(duplicates[0], "GET /api/duplicate") {
		t.Fatalf("duplicates = %v, want GET /api/duplicate", duplicates)
	}
}
