package featbit

import (
	"cmp"
	"encoding/json"
	"regexp"
	"strings"
)

// Like Evaluation Server, accept omitted minor/patch components (including with
// suffixes), but otherwise require SemVer 2.0 syntax. Build metadata is ignored.
var semanticVersionPattern = regexp.MustCompile(`\A(0|[1-9][0-9]*)(?:\.(0|[1-9][0-9]*)(?:\.(0|[1-9][0-9]*))?)?(?:-((?:0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)(?:\.(?:0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*))*))?(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?\z`)

type semanticVersion struct {
	components [3]string
	prerelease []string
}

func parseSemanticVersion(value string) (semanticVersion, bool) {
	match := semanticVersionPattern.FindStringSubmatch(value)
	if match == nil {
		return semanticVersion{}, false
	}
	v := semanticVersion{components: [3]string{match[1], match[2], match[3]}}
	for i := range v.components {
		if v.components[i] == "" {
			v.components[i] = "0"
		}
	}
	if match[4] != "" {
		v.prerelease = strings.Split(match[4], ".")
	}
	return v, true
}

// Validated numeric identifiers have no leading zeroes. Comparing lengths first
// avoids integer overflow even for arbitrarily large version components.
func compareVersionNumber(left, right string) int {
	if result := cmp.Compare(len(left), len(right)); result != 0 {
		return result
	}
	return strings.Compare(left, right)
}

func isVersionNumber(value string) bool {
	for i := range value {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

func (v semanticVersion) compare(other semanticVersion) int {
	for i := range v.components {
		if result := compareVersionNumber(v.components[i], other.components[i]); result != 0 {
			return result
		}
	}
	if len(v.prerelease) == 0 {
		if len(other.prerelease) == 0 {
			return 0
		}
		return 1
	}
	if len(other.prerelease) == 0 {
		return -1
	}
	for i := 0; i < min(len(v.prerelease), len(other.prerelease)); i++ {
		left, right := v.prerelease[i], other.prerelease[i]
		leftNumeric, rightNumeric := isVersionNumber(left), isVersionNumber(right)
		var result int
		switch {
		case leftNumeric && rightNumeric:
			result = compareVersionNumber(left, right)
		case leftNumeric:
			result = -1
		case rightNumeric:
			result = 1
		default:
			result = strings.Compare(left, right)
		}
		if result != 0 {
			return result
		}
	}
	return cmp.Compare(len(v.prerelease), len(other.prerelease))
}

func semanticVersionCondition(userValue, ruleValue, op string) bool {
	user, ok := parseSemanticVersion(userValue)
	if !ok {
		return false
	}
	if op == SemVerIsOneOfClause || op == SemVerNotOneOfClause {
		var values []string
		if err := json.Unmarshal([]byte(ruleValue), &values); err != nil || len(values) == 0 {
			return false
		}
		matches := false
		for _, value := range values {
			version, valid := parseSemanticVersion(value)
			if !valid {
				return false
			}
			// Validate the whole list even after a match: invalid lists never match.
			matches = matches || user.compare(version) == 0
		}
		if op == SemVerNotOneOfClause {
			return !matches
		}
		return matches
	}
	version, ok := parseSemanticVersion(ruleValue)
	if !ok {
		return false
	}
	comparison := user.compare(version)
	switch op {
	case SemVerLtClause:
		return comparison < 0
	case SemVerLeClause:
		return comparison <= 0
	case SemVerGtClause:
		return comparison > 0
	case SemVerGeClause:
		return comparison >= 0
	default:
		return false
	}
}
