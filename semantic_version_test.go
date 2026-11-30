package featbit

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/featbit/featbit-go-sdk/v2/interfaces"
	"github.com/featbit/featbit-go-sdk/v2/internal/types/data"
	"github.com/stretchr/testify/require"
)

func TestSemanticVersionFormat(t *testing.T) {
	valid := []string{"1.2", "0", "4-beta.1", "4+build.2", "4-beta.1+build.2", "4.2-beta+build", "1.2.3", "1.2.3-beta.2+build.01", "1.2.3-01a", "1.2-beta", "1.0.0--", strings.Repeat("1", 257) + ".0.0"}
	invalid := []string{"", "04", "4.", "4..0", "4.01", "4-01", "4-", "4+", "4-beta..1", "4+build..1", "4\n", "1.2.3.4", "v1.2.3", " 1.2.3", "1.2.3 ", "^1.2.3", "01.2.3", "１.2.3", "1.2.03", "1.0.0-beta.01", "1.0.0+é"}
	for _, value := range valid {
		t.Run("valid/"+value, func(t *testing.T) {
			_, ok := parseSemanticVersion(value)
			require.True(t, ok)
		})
	}
	for _, value := range invalid {
		t.Run("invalid/"+value, func(t *testing.T) {
			_, ok := parseSemanticVersion(value)
			require.False(t, ok)
			for _, op := range []string{SemVerLtClause, SemVerLeClause, SemVerGtClause, SemVerGeClause} {
				require.False(t, matchVersionCondition(t, value, "4", op))
				require.False(t, matchVersionCondition(t, "4", value, op))
			}
			for _, op := range []string{SemVerIsOneOfClause, SemVerNotOneOfClause} {
				require.False(t, matchVersionCondition(t, value, `["4"]`, op))
			}
		})
	}
}

func matchVersionCondition(t *testing.T, userValue, ruleValue, op string) bool {
	t.Helper()
	user, err := interfaces.NewUserBuilder("semver-user").Custom("appVersion", userValue).Build()
	require.NoError(t, err)
	return (&evaluator{}).ifUserMatchCondition(&user, &data.Condition{Property: "appVersion", Op: op, Value: ruleValue})
}

func TestSemanticVersionOperators(t *testing.T) {
	for _, tc := range []struct {
		left, right string
		comparison  int
	}{
		{"4", "4.0.0", 0}, {"4.0", "4", 0}, {"4-beta.1", "4.0.0-beta.1", 0},
		{"4+build.2", "4.0.0", 0}, {"4.2-beta+build", "4.2.0-beta", 0},
		{"4-beta.1", "4", -1}, {"4", "3.99.99", 1}, {"1.10.0", "1.9.0", 1},
		{"1.2.0-beta.2", "1.2.0-beta.10", -1}, {"1.3.0-beta.1", "1.2.0", 1},
		{"1.2.0-1", "1.2.0-alpha", -1}, {"1.2.0-alpha", "1.2.0-alpha.1", -1},
		{"1.2.0-A", "1.2.0-a", -1}, {"1.2.3", "1.2.4", -1},
		{"99999999999999999999.0.0", "99999999999999999998.0.0", 1},
		{"1-99999999999999999999", "1-99999999999999999998", 1},
		{"1+build.1", "1+build.2", 0},
	} {
		t.Run(tc.left+"/"+tc.right, func(t *testing.T) {
			check := func(left, right string, comparison int) {
				list, err := json.Marshal([]string{right})
				require.NoError(t, err)
				for op, expected := range map[string]bool{
					SemVerLtClause: comparison < 0, SemVerLeClause: comparison <= 0,
					SemVerGtClause: comparison > 0, SemVerGeClause: comparison >= 0,
					SemVerIsOneOfClause: comparison == 0, SemVerNotOneOfClause: comparison != 0,
				} {
					rule := right
					if op == SemVerIsOneOfClause || op == SemVerNotOneOfClause {
						rule = string(list)
					}
					require.Equal(t, expected, matchVersionCondition(t, left, rule, op), op)
				}
			}
			check(tc.left, tc.right, tc.comparison)
			check(tc.right, tc.left, -tc.comparison)
		})
	}
	// The complete precedence sequence from SemVer 2.0 section 11.
	ordered := []string{"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta", "1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0"}
	for i := 1; i < len(ordered); i++ {
		require.True(t, matchVersionCondition(t, ordered[i-1], ordered[i], SemVerLtClause))
	}
}

func TestSemanticVersionLists(t *testing.T) {
	for _, list := range []string{"", "[]", "null", "[1]", "[null]", `["4",null]`, `["4","bad"]`, `["bad","4"]`, "bad", `"4"`, `{}`, `["4",true]`, `["4",]`, `["4"] []`} {
		t.Run(list, func(t *testing.T) {
			for _, op := range []string{SemVerIsOneOfClause, SemVerNotOneOfClause} {
				for _, user := range []string{"4", "5"} {
					require.False(t, matchVersionCondition(t, user, list, op))
				}
			}
		})
	}
	for _, user := range []string{"4.0.0+build", "5.0.0"} {
		require.Equal(t, user == "4.0.0+build", matchVersionCondition(t, user, `["3.0.0","4"]`, SemVerIsOneOfClause))
		require.Equal(t, user != "4.0.0+build", matchVersionCondition(t, user, `["3.0.0","4"]`, SemVerNotOneOfClause))
	}
	list := `[` + strings.Repeat(`"1.2",`, 100) + `"4"]`
	require.True(t, matchVersionCondition(t, "4", list, SemVerIsOneOfClause))
}

func TestSemanticVersionFlagAndSegmentEvaluation(t *testing.T) {
	conditions := []data.Condition{
		{Property: "appVersion", Op: SemVerGeClause, Value: "4"},
		{Property: "appVersion", Op: SemVerLtClause, Value: "5"},
	}
	segment := &data.Segment{Id: "version-segment", Rules: []data.TargetRule{{Conditions: conditions}}}
	e := newEvaluator(nil, func(key string) *data.Segment {
		if key == segment.Id {
			return segment
		}
		return nil
	})
	for _, viaSegment := range []bool{false, true} {
		ruleConditions := conditions
		if viaSegment {
			ruleConditions = []data.Condition{{Property: IsInSegmentClause, Op: IsOneOfClause, Value: `["version-segment"]`}}
		}
		flag := data.FeatureFlag{
			Key: "version-flag", Enabled: true, VariationType: FlagBoolType,
			Variations:  []data.Variation{{Id: "yes", Value: "true"}, {Id: "no", Value: "false"}},
			Rules:       []data.TargetRule{{Conditions: ruleConditions, Variations: []data.RolloutVariation{{Id: "yes", Rollout: []float64{0, 1}}}}},
			Fallthrough: data.Fallthrough{Variations: []data.RolloutVariation{{Id: "no", Rollout: []float64{0, 1}}}},
		}
		// Exercise the same JSON decoding as synchronized flag data.
		payload, err := json.Marshal(flag)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(payload, &flag))
		for _, tc := range []struct {
			version string
			match   bool
		}{
			{"3.9.9", false}, {"4", true}, {"4.2-beta.1", true}, {"4.2+build.2", true}, {"5", false}, {"v4", false}, {"", false},
		} {
			builder := interfaces.NewUserBuilder("semver-user")
			if tc.version != "" {
				builder.Custom("appVersion", tc.version)
			}
			user, err := builder.Build()
			require.NoError(t, err)
			result := e.evaluate(&flag, &user, nil)
			value, reason := "false", ReasonFallthrough
			if tc.match {
				value, reason = "true", ReasonRuleMatch
			}
			require.Equal(t, value, result.fv, "version=%q segment=%v", tc.version, viaSegment)
			require.Equal(t, reason, result.reason)
		}
	}
	user, err := interfaces.NewUserBuilder("missing-version").Build()
	require.NoError(t, err)
	require.False(t, e.ifUserMatchCondition(&user, &data.Condition{Property: "appVersion", Op: SemVerNotOneOfClause, Value: `["4"]`}))
}

func TestSegmentConditionUsesPropertyWithExplicitOperator(t *testing.T) {
	segment := &data.Segment{Id: "version-segment", Rules: []data.TargetRule{{Conditions: []data.Condition{
		{Property: "appVersion", Op: SemVerGeClause, Value: "4"},
		{Property: "appVersion", Op: SemVerLtClause, Value: "5"},
	}}}}
	e := newEvaluator(nil, func(key string) *data.Segment {
		if key == segment.Id {
			return segment
		}
		return nil
	})
	for _, version := range []string{"4.2", "5", "invalid"} {
		user, err := interfaces.NewUserBuilder("segment-user").Custom("appVersion", version).Build()
		require.NoError(t, err)
		for _, op := range []string{"", IsOneOfClause, NotOneOfClause} {
			for _, property := range []string{IsInSegmentClause, NotInSegmentClause} {
				condition := data.Condition{Property: property, Op: op, Value: `["version-segment"]`}
				expected := version == "4.2"
				if property == NotInSegmentClause {
					expected = !expected
				}
				require.Equal(t, expected, e.ifUserMatchCondition(&user, &condition), "version=%s property=%s op=%s", version, property, op)
			}
		}
	}
}
