package app

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

var configErrors []error

// Configure applies settings (JSON) over cfg and returns it: fields named
// in settings change (names match case-insensitively), the rest keep
// their defaults, maps merge key by key at every depth, and null turns a
// pointer part off. Configurations generated from Nix use it:
//
//	golang.Bundle() // defaults
//	app.Configure(golang.Defaults(), `{"lint": null}`).Bundle()
//
// Errors (unknown fields, wrong types) are reported by Run and
// --check-config.
func Configure[T any](cfg T, settings string) T {
	var tree any
	if err := json.Unmarshal([]byte(settings), &tree); err != nil {
		configErrors = append(configErrors, fmt.Errorf("%T settings: %w", cfg, err))
		return cfg
	}
	if err := merge(reflect.ValueOf(&cfg).Elem(), tree, ""); err != nil {
		configErrors = append(configErrors, fmt.Errorf("%T settings: %w", cfg, err))
	}
	return cfg
}

// merge applies the decoded JSON value src onto dst (addressable).
func merge(dst reflect.Value, src any, path string) error {
	switch dst.Kind() {
	case reflect.Pointer:
		if src == nil {
			dst.SetZero()
			return nil
		}
		if dst.IsNil() {
			dst.Set(reflect.New(dst.Type().Elem()))
		}
		return merge(dst.Elem(), src, path)
	case reflect.Struct:
		obj, ok := src.(map[string]any)
		if !ok {
			return fmt.Errorf("%s: want an object", where(path))
		}
		for k, v := range obj {
			f, ok := field(dst, k)
			if !ok {
				return fmt.Errorf("%s: unknown field %q", where(path), k)
			}
			if err := merge(f, v, join(path, k)); err != nil {
				return err
			}
		}
		return nil
	case reflect.Map:
		obj, ok := src.(map[string]any)
		if !ok || dst.Type().Key().Kind() != reflect.String {
			break
		}
		// A copy, so the caller's defaults are never changed.
		cp := reflect.MakeMap(dst.Type())
		if !dst.IsNil() {
			for _, k := range dst.MapKeys() {
				cp.SetMapIndex(k, dst.MapIndex(k))
			}
		}
		dst.Set(cp)
		for k, v := range obj {
			key := reflect.ValueOf(k).Convert(dst.Type().Key())
			elem := reflect.New(dst.Type().Elem()).Elem()
			if old := dst.MapIndex(key); old.IsValid() {
				elem.Set(old)
				// An interface holding a map merges into a copy of it.
				if elem.Kind() == reflect.Interface && !elem.IsNil() && elem.Elem().Kind() == reflect.Map {
					if _, isObj := v.(map[string]any); isObj {
						inner := reflect.New(elem.Elem().Type()).Elem()
						inner.Set(elem.Elem())
						if err := merge(inner, v, join(path, k)); err != nil { // copies before changing
							return err
						}
						dst.SetMapIndex(key, inner)
						continue
					}
				}
			}
			if v == nil {
				dst.SetMapIndex(key, reflect.Value{}) // null deletes
				continue
			}
			if err := merge(elem, v, join(path, k)); err != nil {
				return err
			}
			dst.SetMapIndex(key, elem)
		}
		return nil
	}
	// Anything else is replaced: decode the subtree into the field type.
	raw, _ := json.Marshal(src)
	v := reflect.New(dst.Type())
	if err := json.Unmarshal(raw, v.Interface()); err != nil {
		return fmt.Errorf("%s: %w", where(path), err)
	}
	dst.Set(v.Elem())
	return nil
}

func field(v reflect.Value, name string) (reflect.Value, bool) {
	t := v.Type()
	for i := range t.NumField() {
		if f := t.Field(i); f.IsExported() && strings.EqualFold(f.Name, name) {
			return v.Field(i), true
		}
	}
	return reflect.Value{}, false
}

func join(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

func where(path string) string {
	if path == "" {
		return "settings"
	}
	return path
}
