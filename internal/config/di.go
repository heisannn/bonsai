package config

import (
	"os"

	"github.com/samber/do/v2"
)

// Provide loads Config from the process environment.
func Provide(do.Injector) (Config, error) {
	return LoadFromEnv(os.Getenv)
}

// Package registers Config.
var Package = do.Package(do.Lazy(Provide))
