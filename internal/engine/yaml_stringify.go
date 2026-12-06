package engine

import (
	"fmt"
	"math/big"
	"reflect"
	"strconv"
	"time"

	"github.com/dop251/goja"
	goyaml "github.com/goccy/go-yaml"
)

// yamlStringify writes value as YAML. It walks the JS value itself rather
// than going through JSON, so ±Infinity and NaN come out as .inf, -.inf and
// .nan, and BigInts keep their digits: YAML.parse reads all of them back.
func yamlStringify(vm *goja.Runtime, value goja.Value) (string, error) {
	y := yamlValues{vm: vm, seen: map[*goja.Object]struct{}{}}
	b, err := goyaml.Marshal(y.convert(value))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// yamlDigits is a BigInt, written as its digits.
type yamlDigits string

func (d yamlDigits) MarshalYAML() ([]byte, error) { return []byte(d), nil }

type yamlValues struct {
	vm   *goja.Runtime
	seen map[*goja.Object]struct{} // The objects and arrays being converted.
}

func (y *yamlValues) convert(value goja.Value) any {
	if value == nil {
		return nil
	}
	rtype := value.ExportType()
	if rtype == nil {
		return nil // null and undefined, as Stringify writes them.
	}
	switch rtype {
	case bigIntType:
		return yamlDigits(value.Export().(*big.Int).String())
	case timeTimeType:
		return value.Export().(time.Time).String()
	}
	switch rtype.Kind() {
	case reflect.Bool:
		return value.ToBoolean()
	case reflect.Int64:
		return value.ToInteger()
	case reflect.Float64:
		return value.ToFloat()
	case reflect.String:
		return value.String()
	case reflect.Map:
		obj := value.ToObject(y.vm)
		y.enter(obj)
		defer delete(y.seen, obj)
		keys := obj.Keys()
		out := make(goyaml.MapSlice, 0, len(keys))
		for _, key := range keys {
			out = append(out, goyaml.MapItem{Key: key, Value: y.convert(obj.Get(key))})
		}
		return out
	case reflect.Slice:
		arr := value.ToObject(y.vm)
		y.enter(arr)
		defer delete(y.seen, arr)
		length := arr.Get("length").ToInteger()
		out := make([]any, 0, length)
		for i := int64(0); i < length; i++ {
			out = append(out, y.convert(arr.Get(strconv.FormatInt(i, 10))))
		}
		return out
	}
	panic(fmt.Sprintf("Unsupported value type: %v", rtype.Kind()))
}

func (y *yamlValues) enter(obj *goja.Object) {
	if _, ok := y.seen[obj]; ok {
		panic(y.vm.NewTypeError("Converting circular structure to JSON"))
	}
	y.seen[obj] = struct{}{}
}
