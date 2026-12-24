package ouvrir

import (
	"github.com/samber/lo"
	"github.com/samber/mo"
)

// tap makes a step of a chain of mo.Result from check: the value goes on as it is, unless
// check fails.
func tap[T any](check func(T) error) func(T) (T, error) {
	return func(value T) (T, error) { return value, check(value) }
}

// present returns the values of options, without those that have none.
func present[T any](options []mo.Option[T]) []T {
	return lo.FilterMap(options, func(option mo.Option[T], _ int) (T, bool) { return option.Get() })
}
