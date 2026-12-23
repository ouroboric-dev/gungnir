package schema

import (
	"reflect"
	"strconv"
	"testing"
)

// fill gives every field of v a value, so that each map, slice and pointer holds something that a copy could share.
func fill(v reflect.Value, depth int) {
	if depth > 8 {
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), depth+1)
	case reflect.Struct:
		for i := range v.NumField() {
			fill(v.Field(i), depth+1)
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0), depth+1)
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		key, val := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(key, depth+1)
		fill(val, depth+1)
		v.SetMapIndex(key, val)
	case reflect.String:
		v.SetString("x" + strconv.Itoa(depth))
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Int:
		v.SetInt(1)
	case reflect.Float64:
		v.SetFloat(0.5)
	}
}

// references records every map, slice and pointer under v, by address, with the path that reaches it.
func references(v reflect.Value, path string, out map[uintptr]string) {
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			out[v.Pointer()] = path
			references(v.Elem(), path, out)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			references(v.Field(i), path+"."+v.Type().Field(i).Name, out)
		}
	case reflect.Slice:
		if v.Len() > 0 {
			out[v.Pointer()] = path
		}
		for i := range v.Len() {
			references(v.Index(i), path+"[]", out)
		}
	case reflect.Map:
		if !v.IsNil() {
			out[v.Pointer()] = path
		}
		for it := v.MapRange(); it.Next(); {
			references(it.Value(), path+"{}", out)
		}
	}
}

func TestStandaloneViewSharesNothingWithThePack(t *testing.T) {
	var p Pack
	fill(reflect.ValueOf(&p).Elem(), 0)
	loaded := map[uintptr]string{}
	references(reflect.ValueOf(&p), "pack", loaded)

	view := map[uintptr]string{}
	references(reflect.ValueOf(p.Standalone()), "view", view)

	for addr, at := range view {
		if from, shared := loaded[addr]; shared {
			t.Errorf("%s shares %s with the loaded pack", at, from)
		}
	}
}
