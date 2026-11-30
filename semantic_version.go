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

// semanticVersion parses and compares versions using SemVer 2.0 rules.
// As an extension to the standard, missing minor and patch numbers default to zero,
// including versions with suffixes: "4-beta.1" is treated as "4.0.0-beta.1".
// See https://semver.org/, especially section 11 for version comparison rules.
type semanticVersion struct {
	// Major, minor and patch components, e.g. "4.2" becomes ["4", "2", "0"].
	components [3]string
	// Dot-separated pre-release identifiers, e.g. "beta.1" becomes ["beta", "1"];
	// empty for a release without a pre-release suffix.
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

// compare compares this version with another parsed version to determine which
// is greater. It returns a negative number if this version is smaller than other,
// zero if they are equal, or a positive number if this version is greater.
// Build metadata does not affect precedence: 1.0.0+build.1 and 1.0.0+build.2 compare equally.
func (v semanticVersion) compare(other semanticVersion) int {
	// Compare major, minor and patch numerically, in that order. The first difference wins:
	// 2.0.0 > 1.99.99, 1.10.0 > 1.9.99, and 1.2.4 > 1.2.3.
	// Parsed numeric components have no leading zeroes, so compareVersionNumber can
	// compare them without converting to a fixed-width integer or risking numeric overflow.
	for i := range v.components {
		if result := compareVersionNumber(v.components[i], other.components[i]); result != 0 {
			return result
		}
	}
	// With identical major/minor/patch components, a release without a pre-release
	// suffix has higher precedence than a pre-release: 1.0.0 > 1.0.0-beta.
	// If neither version has a suffix, they have equal precedence.
	if len(v.prerelease) == 0 {
		if len(other.prerelease) == 0 {
			return 0
		}
		return 1
	}
	if len(other.prerelease) == 0 {
		return -1
	}
	// Both versions have pre-release suffixes. Compare their dot-separated identifiers
	// from left to right, stopping at the first difference (e.g. "beta.2" => ["beta", "2"]).
	for i := 0; i < min(len(v.prerelease), len(other.prerelease)); i++ {
		left, right := v.prerelease[i], other.prerelease[i]
		leftNumeric, rightNumeric := isVersionNumber(left), isVersionNumber(right)
		// Two numeric identifiers compare numerically: beta.2 < beta.10.
		// A numeric identifier has lower precedence than a non-numeric one: 1 < alpha.
		// Two non-numeric identifiers compare by ordinal character order, case-sensitively:
		// alpha < beta and A < a. Parsing restricts identifiers to ASCII letters, digits and '-'.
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
	// All shared identifiers are equal. The longer suffix has higher precedence:
	// 1.0.0-alpha < 1.0.0-alpha.1. Equal lengths mean equal version precedence.
	return cmp.Compare(len(v.prerelease), len(other.prerelease))
}

// semanticVersionCondition checks whether the user's version matches a SemVer rule.
// userValue is the version from the user's attribute, and op is the SemVer operator.
// ruleValue is a JSON array of version strings for IsOneOf/NotOneOf, or a single
// version for comparisons. It returns true when the condition matches, and false
// for invalid versions, invalid or empty lists, or unsupported operators.
func semanticVersionCondition(userValue, ruleValue, op string) bool {
	user, ok := parseSemanticVersion(userValue)
	if !ok {
		return false
	}
	if op == SemVerIsOneOfClause || op == SemVerNotOneOfClause {
		// Invalid or empty lists never match, even for NotOneOf.
		var values []string
		if err := json.Unmarshal([]byte(ruleValue), &values); err != nil || len(values) == 0 {
			return false
		}
		// Compare versions rather than raw strings: "4", "4.0.0", and "4.0.0+build.1"
		// are equal because missing components default to zero and build metadata is ignored.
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
	// <, <=, >, and >= compare against a single version.
	version, ok := parseSemanticVersion(ruleValue)
	if !ok {
		return false
	}
	// compare handles numeric components and pre-release identifiers. A negative result
	// means the user's version is smaller, zero means equal, and a positive result means greater.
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
