package economy

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
)

// isJSON says whether a mission file is JSON (cfggameplay.json and the
// like); the rest are XML.
func isJSON(p string) bool { return strings.EqualFold(path.Ext(p), ".json") }

// editable says whether the workspace takes a mission file: XML or JSON.
func editable(p string) bool {
	e := strings.ToLower(path.Ext(p))
	return e == ".xml" || e == ".json"
}

// checkContent is nil when the file parses as what its name says it is.
func checkContent(p, source string) error {
	if isJSON(p) {
		return jsonError(source)
	}
	_, err := ParseXML(source)
	return err
}

// jsonError is nil for valid JSON, else what's wrong and on which line.
func jsonError(source string) error {
	src := strings.TrimPrefix(source, "\ufeff")
	var v any
	err := json.Unmarshal([]byte(src), &v)
	var se *json.SyntaxError
	if errors.As(err, &se) {
		at := min(int(se.Offset), len(src))
		return fmt.Errorf("invalid JSON on line %d: %v", 1+strings.Count(src[:at], "\n"), se)
	}
	if err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	return nil
}

// ValidateFile checks that the file parses: XML well-formed, JSON valid.
// Central Economy cross-file and domain rules will be layered on after
// discovery and typed models are implemented.
func ValidateFile(path, source string) ValidationResult {
	if strings.TrimSpace(source) == "" {
		return ValidationResult{Issues: []Issue{{Severity: SeverityError, Code: "file.empty", Message: "The file is empty.", File: path}}}
	}
	if !isJSON(path) {
		return ValidateXML(path, source)
	}
	result := ValidationResult{Valid: true, Issues: []Issue{}}
	if err := jsonError(source); err != nil {
		result.Valid = false
		result.Issues = append(result.Issues, Issue{Severity: SeverityError, Code: "json.invalid", Message: err.Error(), File: path})
	}
	return result
}
