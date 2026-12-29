package dbextra

import (
	"fmt"
	"net/url"
	"strings"
)

// ParseDbExtras parses dbExtras and returns a properly escaped query string.
// For PostgreSQL, it appends "-c timezone=UTC" to the options field.
// For MySQL/TiDB, it returns the params as-is (timezone is handled via loc parameter).
func ParseDbExtras(dbExtras string, driver string) (string, error) {
	params, err := parseQSL(
		dbExtras, false, false, "utf-8", "replace", 0, "&",
	)
	if err != nil {
		return "", fmt.Errorf("parse db extras failed: %w", err)
	}

	// Apply driver-specific transformations
	if driver == "postgres" {
		// PostgreSQL: Merge options with timezone using -c flag
		if baseOptions, ok := params["options"]; ok && baseOptions != "" {
			params["options"] = fmt.Sprintf("%s -c timezone=UTC", baseOptions)
		} else {
			params["options"] = "-c timezone=UTC"
		}
	}

	// Encode all key=value pairs
	var encoded []string
	for key, value := range params {
		encoded = append(encoded, fmt.Sprintf("%s=%s", escape(key), escape(value)))
	}

	return strings.Join(encoded, "&"), nil
}

// escape replaces '+' with '%20' to make it compatible with PostgreSQL DSN expectations.
func escape(s string) string {
	return strings.ReplaceAll(url.QueryEscape(s), "+", "%20")
}

// parseQSL parses a query string into a key-value map.
func parseQSL(
	qs string,
	keepBlankValues, strictParsing bool,
	encoding, errors string,
	maxNumFields int,
	separator string,
) (map[string]string, error) {
	result := make(map[string]string)

	if qs == "" {
		return result, nil
	}

	if maxNumFields > 0 {
		numFields := strings.Count(qs, separator) + 1
		if numFields > maxNumFields {
			return nil, fmt.Errorf("max number of fields exceeded")
		}
	}

	pairs := strings.SplitSeq(qs, separator)

	for pair := range pairs {
		if pair == "" && !strictParsing {
			continue
		}

		parts := strings.SplitN(pair, "=", 2)
		key := parts[0]
		var value string
		if len(parts) > 1 {
			value = parts[1]
		} else if strictParsing {
			return nil, fmt.Errorf("bad query field: %s", pair)
		}

		if value == "" && !keepBlankValues {
			continue
		}

		decodedKey, err := unquotePlus(key)
		if err != nil {
			return nil, fmt.Errorf("decode key failed: %w", err)
		}
		decodedValue, err := unquotePlus(value)
		if err != nil {
			return nil, fmt.Errorf("decode value failed: %w", err)
		}

		result[decodedKey] = decodedValue
	}

	return result, nil
}

// unquotePlus decodes percent-encoded strings and replaces '+' with space.
func unquotePlus(s string) (string, error) {
	s = strings.ReplaceAll(s, "+", " ")
	return url.QueryUnescape(s)
}
