package miso

import (
	"os"
	"path"
	"testing"

	"github.com/curtisnewbie/miso/util/osutil"
	"github.com/gin-gonic/gin"
)

// Prepare Test Environment
//
// Before calling this method, you should make sure related modules are imported in go test file, or else the dependencies may not be bootstrapped properly.
func PrepareTestEnv(t *testing.T) Rail {
	rail := EmptyRail()
	SetProp(PropAppTestEnv, true)

	App().Config().defaultReadConfigFromFile(os.Args, tryFindTestConfFile(rail, t))

	if err := App().callConfigLoaders(rail); err != nil {
		t.Fatal(err)
	}

	if err := App().configureLogging(); err != nil {
		t.Fatal(err)
	}

	if err := App().callPreServerBootstrap(rail); err != nil {
		t.Fatal(err)
	}
	if err := App().callBoostrapComp(rail); err != nil {
		t.Fatal(err)
	}
	if err := App().callPostServerBoot(rail); err != nil {
		t.Fatal(err)
	}

	// marked as fully bootstrapped
	App().fullyBoostrapped.Store(true)

	return rail
}

// TestRouter builds a *gin.Engine with TraceMiddleware and every route registered through the Http* functions (including generated RegisterApi and HttpAny). It does not start the server, run bootstrap callbacks or add health/debug/auth routes, and it leaves the route registry intact so it can be called per test.
//
// Call the generated RegisterApi once per process, then call TestRouter in each test:
//
//	web.RegisterApi()
//	engine := miso.TestRouter()
func TestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.Use(TraceMiddleware())
	mountRegisteredRoutes(engine, false)
	return engine
}

func tryFindTestConfFile(rail Rail, t *testing.T) string {
	cf := "conf.yml"
	wdir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := wdir
	mf := "go.mod"
	for {
		cpath := path.Join(dir, cf)
		ok, err := osutil.FileExists(cpath)
		if err != nil {
			t.Fatal(err)
		}
		if ok {
			return cpath
		}
		mpath := path.Join(dir, mf)
		if osutil.TryFileExists(mpath) {
			// already the top level in project directory, give up
			break
		}
		dir = path.Dir(dir) // go up one level
	}

	rail.Warnf("Config file `%v` not found in project directory", cf)
	return ""
}
