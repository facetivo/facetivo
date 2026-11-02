package tooling

import (
	"encoding/json"
	"reflect"
	"strings"
)

// rawMessage is a field that holds JSON as it was written rather than a value of a Go type: read and handed on as it
// stands, and a shape of its own to describe only by saying that.
var rawMessage = reflect.TypeOf(json.RawMessage{})

func InputSchema(target reflect.Type) map[string]any {
	defs := map[string]any{}
	schema := objectSchema(target, nil, defs)
	if len(defs) > 0 {
		schema["$defs"] = defs
	}
	return schema
}

// SelfDescribing is a type whose grammar is not a struct tag: a node whose kind decides which of
// its fields exist. The definition is written once and referred to from every place it appears, so
// a recursive shape does not grow with its depth.
type SelfDescribing interface {
	SchemaName() string
	SchemaDef() map[string]any
}

// objectSchema is one object's schema, and `above` is the structs being described on the way down to it.
//
// The chain is carried because a vocabulary may point at itself: a container holds cells and a cell may hold a container,
// so a walk that follows the types without remembering where it has been never comes back. That is not a slow schema, it
// is a stack overflow — and it happens the first time a tool is offered to a model, which is to say it takes the whole
// process down rather than refusing one request.
func objectSchema(target reflect.Type, above []reflect.Type, defs map[string]any) map[string]any {
	below := append(append(make([]reflect.Type, 0, len(above)+1), above...), target)
	properties := map[string]any{}
	required := make([]string, 0, target.NumField())

	for index := 0; index < target.NumField(); index++ {
		field := target.Field(index)
		if !field.IsExported() {
			continue
		}
		// An embedded struct is not a field of its own: its fields are this object's, which is what a caller writes and what
		// a JSON reader takes. Describing it as a field would name something nobody may send, and leave everything it carries
		// undescribed — so a type that is one shape in two places would be one shape here and none there.
		if field.Anonymous && field.Tag.Get("json") == "" {
			embedded := field.Type
			if embedded.Kind() == reflect.Pointer {
				embedded = embedded.Elem()
			}
			if embedded.Kind() == reflect.Struct {
				inner := objectSchema(embedded, below, defs)
				for name, property := range inner["properties"].(map[string]any) {
					properties[name] = property
				}
				if own, ok := inner["required"].([]string); ok {
					required = append(required, own...)
				}
				continue
			}
		}
		name, optional := jsonName(field)
		if name == "-" {
			continue
		}
		properties[name] = fieldSchema(field, below, defs)
		if !optional {
			required = append(required, name)
		}
	}

	schema := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

func fieldSchema(field reflect.StructField, above []reflect.Type, defs map[string]any) map[string]any {
	schema := typeSchema(field.Type, above, defs)
	if description := strings.TrimSpace(field.Tag.Get("desc")); description != "" {
		schema["description"] = description
	}
	if values := strings.TrimSpace(field.Tag.Get("enum")); values != "" {
		schema["enum"] = strings.Split(values, ",")
	}
	return schema
}

func typeSchema(target reflect.Type, above []reflect.Type, defs map[string]any) map[string]any {
	switch target.Kind() {
	case reflect.Pointer:
		return typeSchema(target.Elem(), above, defs)
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	case reflect.Interface:
		// A value whose kind is the caller's to choose — a drawing's switch takes whatever that switch takes — so nothing is
		// said about the type here: naming one would refuse every other, and the field's own description says which it is.
		return map[string]any{}
	case reflect.Slice, reflect.Array:
		// A raw message is not a list of the bytes it is made of: it is the JSON somebody wrote, read and handed on as it
		// stands, and a schema calling it an array of integers describes a shape no caller may send.
		if target == rawMessage {
			return map[string]any{}
		}
		return map[string]any{"type": "array", "items": typeSchema(target.Elem(), above, defs)}
	case reflect.Map:
		// An object is described by what its values are as much as by being an object: a slot's keys, a binding and a
		// dataset's formats are all maps, and a caller who cannot tell what goes in one fills it in wrongly.
		return map[string]any{"type": "object", "additionalProperties": typeSchema(target.Elem(), above, defs)}
	case reflect.Struct:
		if own, ok := reflect.New(target).Interface().(SelfDescribing); ok {
			name := own.SchemaName()
			if _, seen := defs[name]; !seen {
				defs[name] = own.SchemaDef()
			}
			return map[string]any{"$ref": "#/$defs/" + name}
		}
		if described(above, target) {
			// A struct already being described above this one. It is written as the object it is and left at that: the
			// level that describes it first is the one that says what is inside it, and following it here would be a
			// shape with no end. Nothing is refused by saying only this — an object with no stated properties is still
			// an object a model may fill in, which is what a container inside a container has to remain.
			return map[string]any{"type": "object"}
		}
		return objectSchema(target, above, defs)
	default:
		return map[string]any{"type": "string"}
	}
}

// described says whether this type is one of the ones being written down on the way here.
func described(above []reflect.Type, target reflect.Type) bool {
	for _, one := range above {
		if one == target {
			return true
		}
	}
	return false
}

func jsonName(field reflect.StructField) (string, bool) {
	tag := field.Tag.Get("json")
	if tag == "-" {
		return "-", false
	}
	name, options, _ := strings.Cut(tag, ",")
	if name == "" {
		name = field.Name
	}
	return name, strings.Contains(options, "omitempty")
}
