package ouvrir

// tap makes a step of a chain of mo.Result from check: the value goes on as it is, unless
// check fails.
func tap[T any](check func(T) error) func(T) (T, error) {
	return func(value T) (T, error) { return value, check(value) }
}
