package config

import "reflect"

// Merge applies src over dst. Objects (structs and maps) merge key by key;
// scalars and arrays set in src replace the value in dst. A scalar is "set"
// when it is not its zero value, a pointer, slice or map when it is non-nil.
// A PermissionRule is atomic because the order of its patterns matters.
// dst is modified; values taken from src are deep-copied so later merges never
// alias a layer.
func Merge(dst *Config, src Config) {
	mergeValue(reflect.ValueOf(dst).Elem(), reflect.ValueOf(src))
}

var permissionRuleType = reflect.TypeOf(PermissionRule{})

// wholeType is implemented by struct values that a later layer replaces
// whole (Formatters).
var wholeType = reflect.TypeOf((*interface{ replacedWhole() })(nil)).Elem()

func mergeValue(dst, src reflect.Value) {
	switch src.Kind() {
	case reflect.Struct:
		if src.Type() == permissionRuleType {
			if !src.IsZero() {
				dst.Set(cloneValue(src))
			}
			return
		}
		for i := 0; i < src.NumField(); i++ {
			if src.Type().Field(i).IsExported() {
				mergeValue(dst.Field(i), src.Field(i))
			}
		}
	case reflect.Map:
		if src.IsNil() {
			return
		}
		if dst.IsNil() {
			dst.Set(reflect.MakeMapWithSize(src.Type(), src.Len()))
		}
		it := src.MapRange()
		for it.Next() {
			k, sv := it.Key(), it.Value()
			dv := dst.MapIndex(k)
			switch {
			case !dv.IsValid():
				dst.SetMapIndex(k, cloneValue(sv))
			case isObject(sv):
				m := reflect.New(sv.Type()).Elem()
				m.Set(cloneValue(dv))
				mergeValue(m, sv)
				dst.SetMapIndex(k, m)
			case sv.Kind() == reflect.Interface && !sv.IsNil() && sv.Elem().Kind() == reflect.Map:
				if dv.Kind() == reflect.Interface && !dv.IsNil() && dv.Elem().Kind() == reflect.Map {
					m := reflect.New(sv.Type()).Elem()
					m.Set(cloneValue(dv))
					mergeAnyMap(m.Elem(), sv.Elem())
					dst.SetMapIndex(k, m)
					continue
				}
				dst.SetMapIndex(k, cloneValue(sv))
			default:
				dst.SetMapIndex(k, cloneValue(sv))
			}
		}
	case reflect.Pointer:
		if src.IsNil() {
			return
		}
		if src.Elem().Kind() == reflect.Struct && !src.Type().Elem().Implements(wholeType) {
			n := reflect.New(src.Elem().Type())
			if !dst.IsNil() {
				n.Elem().Set(cloneValue(dst.Elem()))
			}
			mergeValue(n.Elem(), src.Elem())
			dst.Set(n)
			return
		}
		dst.Set(cloneValue(src))
	case reflect.Slice:
		if !src.IsNil() {
			dst.Set(cloneValue(src))
		}
	default:
		if !src.IsZero() {
			dst.Set(src)
		}
	}
}

func isObject(v reflect.Value) bool {
	return v.Kind() == reflect.Struct && v.Type() != permissionRuleType
}

// mergeAnyMap merges two map[string]any values (provider options) key by key.
// dst must be an addressable-by-copy map that this call may modify.
func mergeAnyMap(dst, src reflect.Value) {
	it := src.MapRange()
	for it.Next() {
		k, sv := it.Key(), it.Value()
		dv := dst.MapIndex(k)
		if dv.IsValid() && dv.Kind() == reflect.Interface && sv.Kind() == reflect.Interface &&
			!dv.IsNil() && !sv.IsNil() && dv.Elem().Kind() == reflect.Map && sv.Elem().Kind() == reflect.Map {
			m := reflect.New(sv.Type()).Elem()
			m.Set(cloneValue(dv))
			mergeAnyMap(m.Elem(), sv.Elem())
			dst.SetMapIndex(k, m)
			continue
		}
		dst.SetMapIndex(k, cloneValue(sv))
	}
}

// cloneValue deep-copies maps, slices, pointers and interfaces holding them.
func cloneValue(v reflect.Value) reflect.Value {
	switch v.Kind() {
	case reflect.Map:
		if v.IsNil() {
			return v
		}
		m := reflect.MakeMapWithSize(v.Type(), v.Len())
		it := v.MapRange()
		for it.Next() {
			m.SetMapIndex(it.Key(), cloneValue(it.Value()))
		}
		return m
	case reflect.Slice:
		if v.IsNil() {
			return v
		}
		s := reflect.MakeSlice(v.Type(), v.Len(), v.Len())
		for i := 0; i < v.Len(); i++ {
			s.Index(i).Set(cloneValue(v.Index(i)))
		}
		return s
	case reflect.Pointer:
		if v.IsNil() {
			return v
		}
		p := reflect.New(v.Type().Elem())
		p.Elem().Set(cloneValue(v.Elem()))
		return p
	case reflect.Interface:
		if v.IsNil() {
			return v
		}
		n := reflect.New(v.Type()).Elem()
		n.Set(cloneValue(v.Elem()))
		return n
	case reflect.Struct:
		n := reflect.New(v.Type()).Elem()
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				n.Field(i).Set(cloneValue(v.Field(i)))
			}
		}
		return n
	}
	return v
}
