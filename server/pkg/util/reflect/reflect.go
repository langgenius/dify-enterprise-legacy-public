package reflectHelper

import (
	"fmt"
	"reflect"
)

/** ForEachVisibleField iterates over all visible fields of a struct and applies the provided function to each field.
 * @param v The struct to iterate over.
 * @param fn The function to apply to each field. It takes a struct field and its value as parameters.
 * @return An error if the function returns an error for any field.
 */
func ForEachVisibleField(v any, fn func(field reflect.StructField, value reflect.Value) error) error {
	val := reflect.ValueOf(v)
	if val.Kind() == reflect.Pointer {
		val = val.Elem()
	}

	if val.Kind() != reflect.Struct {
		return fmt.Errorf("expected struct or pointer to struct, got %T", v)
	}

	properties := reflect.VisibleFields(val.Type())
	for _, property := range properties {
		fieldValue := val.FieldByIndex(property.Index)
		if err := fn(property, fieldValue); err != nil {
			return err
		}
	}
	return nil
}
