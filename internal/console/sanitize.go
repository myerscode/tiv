package console

import (
	"reflect"
	"strings"
	"unicode"
)

// sanitize replaces, in place, every control character in every string
// reachable from v. Values in a plan or state come from infrastructure the
// reader may not control (a tag, a for_each key), and a raw ESC in one would
// reach the terminal as an escape sequence: retitling the window, or hiding
// and rewriting what is on screen. Newline and tab are kept.
func sanitize(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return
		}
		if v.Kind() == reflect.Interface {
			// An interface holds a copy that cannot be set through, so replace it.
			elem := reflect.New(v.Elem().Type()).Elem()
			elem.Set(v.Elem())
			sanitize(elem)
			v.Set(elem)
			return
		}
		sanitize(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Field(i).CanSet() {
				sanitize(v.Field(i))
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			sanitize(v.Index(i))
		}
	case reflect.Map:
		for _, key := range v.MapKeys() {
			elem := reflect.New(v.Type().Elem()).Elem()
			elem.Set(v.MapIndex(key))
			sanitize(elem)
			newKey := reflect.New(key.Type()).Elem()
			newKey.Set(key)
			sanitize(newKey)
			v.SetMapIndex(key, reflect.Value{}) // delete the old key
			v.SetMapIndex(newKey, elem)
		}
	case reflect.String:
		v.SetString(visible(v.String()))
	}
}

// visible swaps control characters for a printable stand-in: the Unicode
// control picture for C0 characters (ESC becomes ␛), U+FFFD for the rest.
func visible(s string) string {
	if !strings.ContainsFunc(s, isUnsafe) {
		return s
	}
	return strings.Map(func(r rune) rune {
		switch {
		case !isUnsafe(r):
			return r
		case r < 0x20:
			return 0x2400 + r
		case r == 0x7f:
			return 0x2421
		}
		return unicode.ReplacementChar
	}, s)
}

func isUnsafe(r rune) bool {
	// RuneError covers invalid bytes such as a lone 0x9b, a CSI in 8-bit terminals.
	return r == unicode.ReplacementChar || (unicode.IsControl(r) && r != '\n' && r != '\t')
}
