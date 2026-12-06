package config

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// EffortLevels keeps published policies comparable and immutable. Its wire form is an array.
type EffortLevels string

func (e EffortLevels) Values() []string {
	if e == "" {
		return nil
	}
	return strings.Split(string(e), ",")
}
func (e EffortLevels) MarshalJSON() ([]byte, error) { return json.Marshal(e.Values()) }
func (e *EffortLevels) UnmarshalJSON(raw []byte) error {
	var levels []string
	if err := json.Unmarshal(raw, &levels); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, level := range levels {
		switch level {
		case "minimal", "low", "medium", "high", "xhigh", "max":
		default:
			return fmt.Errorf("声明的思考档位无效")
		}
		if seen[level] {
			return fmt.Errorf("声明的思考档位重复")
		}
		seen[level] = true
	}
	*e = EffortLevels(strings.Join(levels, ","))
	return nil
}
func (p *ModelPolicy) DateDeclaration() {
	if p.DeclaredEffortLevels != "" {
		p.DeclaredAt = time.Now().UTC().Format(time.DateOnly)
	} else {
		p.DeclaredAt = ""
	}
}
func (p ModelPolicy) validateDeclaration() error {
	if p.DeclaredEffortLevels == "" && p.DeclaredAt == "" {
		return nil
	}
	if _, err := time.Parse(time.DateOnly, p.DeclaredAt); err != nil || p.DeclaredEffortLevels == "" {
		return fmt.Errorf("声明须包含档位和有效日期")
	}
	return nil
}
