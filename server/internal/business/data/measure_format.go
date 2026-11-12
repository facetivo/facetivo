package data

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
)

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

func checkMeasureFormat(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	format, err := readFormat(raw)
	if err != nil || format == nil {
		return "format must be a JSON object"
	}
	choices := map[string][]string{
		"unit":      {"none", "short", "currency", "percent", "pp", "bytes", "duration", "scientific"},
		"bytesMode": {"binary", "decimal"}, "sign": {"auto", "always"},
		"scale": {"ratio", "percent"}, "direction": {"increaseGood", "decreaseGood"},
	}
	for key, value := range format {
		if allowed, ok := choices[key]; ok {
			text, isText := value.(string)
			valid := false
			for _, one := range allowed {
				valid = valid || isText && text == one
			}
			if !valid {
				return fmt.Sprintf("invalid %s", key)
			}
			continue
		}
		switch key {
		case "decimals":
			places, ok := value.(float64)
			if !ok || places < 0 || places > 6 || math.Trunc(places) != places {
				return "decimals must be an integer from 0 to 6"
			}
		case "fixedDecimals":
			if _, ok := value.(bool); !ok {
				return "fixedDecimals must be a boolean"
			}
		case "currency":
			code, ok := value.(string)
			if !ok || !currencyCode.MatchString(code) {
				return "currency must be a three-letter uppercase code"
			}
		default:
			return fmt.Sprintf("unknown display setting %s", key)
		}
	}
	if _, ok := format["scale"]; ok && format["unit"] != "percent" && format["unit"] != "pp" {
		return "scale is only valid for percent or pp"
	}
	return ""
}

func measureFormatJSON(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	return raw
}
