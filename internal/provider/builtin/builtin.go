// Package builtin registers the adapters shipped with Cadence.
package builtin

import (
	"cadence/internal/provider"
	"cadence/internal/provider/erapi"
	"cadence/internal/provider/frankfurter"
	"cadence/internal/provider/iconify"
	"cadence/internal/provider/simpleicons"
)

// Registry returns a registry with every built-in driver.
func Registry() *provider.Registry {
	r := provider.NewRegistry()
	r.RegisterExchange(frankfurter.Info, frankfurter.New)
	r.RegisterExchange(erapi.Info, erapi.New)
	r.RegisterIcon(iconify.Info, iconify.New)
	r.RegisterIcon(simpleicons.Info, simpleicons.New)
	return r
}
