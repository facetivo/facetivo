package querylang

import (
	"fmt"
	"math"
	"strings"
)

// CompareLocal orders two values of the same kind; ok is false when they are not comparable.
func CompareLocal(a, b any) (int, bool) {
	if a == nil || b == nil {
		return 0, false
	}
	switch left := a.(type) {
	case float64:
		right, ok := LocalNumber(b)
		if !ok {
			return 0, false
		}
		switch {
		case left < right:
			return -1, true
		case left > right:
			return 1, true
		}
		return 0, true
	case string:
		right, ok := b.(string)
		if !ok {
			return 0, false
		}
		return strings.Compare(left, right), true
	case bool:
		right, ok := b.(bool)
		if !ok {
			return 0, false
		}
		switch {
		case left == right:
			return 0, true
		case !left:
			return -1, true
		}
		return 1, true
	}
	return 0, false
}

// truth is a value read as a condition: an absent value is not true.
func LocalNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case bool:
		if typed {
			return 1, true
		}
		return 0, true
	}
	return 0, false
}

func LocalScalar(name string) bool {
	spec, ok := Function(name)
	return ok && spec.Local != nil
}

func EvalLocal(name string, args []any) (any, error) {
	spec, ok := Function(name)
	if !ok || spec.Local == nil || !spec.Accepts(len(args)) {
		return nil, fmt.Errorf("%s cannot be computed over rows the platform keeps", name)
	}
	return spec.Local(args)
}

func textLocal(convert func(string) string) func([]any) (any, error) {
	return func(args []any) (any, error) {
		text, ok := args[0].(string)
		if !ok {
			return nil, fmt.Errorf("expected text")
		}
		return convert(text), nil
	}
}

func textContainsLocal(args []any) (any, error) {
	haystack, ok := args[0].(string)
	needle, text := args[1].(string)
	if !ok || !text {
		return nil, fmt.Errorf("expected two text arguments")
	}
	return strings.Contains(haystack, needle), nil
}

func lengthLocal(args []any) (any, error) {
	text, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("expected text")
	}
	return float64(len([]rune(text))), nil
}

func numberLocal(convert func(float64) float64) func([]any) (any, error) {
	return func(args []any) (any, error) {
		value, ok := LocalNumber(args[0])
		if !ok {
			return nil, fmt.Errorf("expected a number")
		}
		return convert(value), nil
	}
}

func scaledLocal(convert func(float64) float64) func([]any) (any, error) {
	return func(args []any) (any, error) {
		value, ok := LocalNumber(args[0])
		if !ok {
			return nil, fmt.Errorf("expected a number")
		}
		digits := 0.0
		if len(args) > 1 {
			digits, _ = LocalNumber(args[1])
		}
		scale := math.Pow(10, digits)
		return convert(value*scale) / scale, nil
	}
}

func nullIfLocal(args []any) (any, error) {
	if compared, ok := CompareLocal(args[0], args[1]); ok && compared == 0 {
		return nil, nil
	}
	return args[0], nil
}

func coalesceLocal(args []any) (any, error) {
	for _, arg := range args {
		if arg != nil {
			return arg, nil
		}
	}
	return nil, nil
}

func substrLocal(args []any) (any, error) {
	text, ok := args[0].(string)
	if !ok {
		return nil, fmt.Errorf("substr needs text")
	}
	runes := []rune(text)
	from, _ := LocalNumber(args[1])
	start := max(0, int(from)-1)
	if start >= len(runes) {
		return "", nil
	}
	count, _ := LocalNumber(args[2])
	end := min(len(runes), max(start, start+int(count)))
	return string(runes[start:end]), nil
}

func concatLocal(args []any) (any, error) {
	var out strings.Builder
	for _, arg := range args {
		if arg != nil {
			out.WriteString(fmt.Sprint(arg))
		}
	}
	return out.String(), nil
}
