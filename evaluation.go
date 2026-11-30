package featbit

import (
	"context"
	. "github.com/featbit/featbit-go-sdk/v2/interfaces"
	"github.com/featbit/featbit-go-sdk/v2/internal/types/data"
	"github.com/featbit/featbit-go-sdk/v2/internal/util/log"
	"log/slog"
)

// Deprecated: use GeClause, GtClause, LeClause, or LtClause.
const ThanClause = "Than"

const (
	ReasonFlagOff          = "flag off"
	ReasonTargetMatch      = "target match"
	ReasonRuleMatch        = "rule match"
	ReasonFallthrough      = "fall through all rules"
	ReasonClientNotReady   = "client not ready"
	ReasonFlagNotFound     = "flag not found"
	ReasonWrongType        = "wrong type"
	ReasonUserNotSpecified = "user not specified"
	ReasonError            = "error in evaluation"
	FlagNameUnknown        = "flag Name unknown"
	GeClause               = "BiggerEqualThan"
	GtClause               = "BiggerThan"
	LeClause               = "LessEqualThan"
	LtClause               = "LessThan"
	EqClause               = "Equal"
	NeqClause              = "NotEqual"
	ContainsClause         = "Contains"
	NotContainClause       = "NotContain"
	IsOneOfClause          = "IsOneOf"
	NotOneOfClause         = "NotOneOf"
	SemVerIsOneOfClause    = "SemVerIsOneOf"
	SemVerNotOneOfClause   = "SemVerNotOneOf"
	SemVerLtClause         = "SemVerLessThan"
	SemVerLeClause         = "SemVerLessEqualThan"
	SemVerGtClause         = "SemVerBiggerThan"
	SemVerGeClause         = "SemVerBiggerEqualThan"
	StartsWithClause       = "StartsWith"
	EndsWithClause         = "EndsWith"
	IsTrueClause           = "IsTrue"
	IsFalseClause          = "IsFalse"
	MatchRegexClause       = "MatchRegex"
	NotMatchRegexClause    = "NotMatchRegex"
	IsInSegmentClause      = "User is in segment"
	NotInSegmentClause     = "User is not in segment"
	FlagJsonType           = "json"
	FlagBoolType           = "boolean"
	FlagNumericType        = "number"
	FlagStringType         = "string"
)

type evaluator struct {
	logger     Logger
	getFlag    func(key string) *data.FeatureFlag
	getSegment func(key string) *data.Segment
	funcSlice  []func(*data.FeatureFlag, *FBUser) (*evalResult, bool)
}

func newEvaluator(getFlag func(key string) *data.FeatureFlag,
	getSegment func(key string) *data.Segment, loggers ...Logger) *evaluator {
	var logger Logger
	if len(loggers) > 0 {
		logger = loggers[0]
	}
	e := &evaluator{getFlag: getFlag, getSegment: getSegment, logger: log.OrDiscard(logger)}
	fs := []func(*data.FeatureFlag, *FBUser) (*evalResult, bool){
		e.matchFeatureFlagDisabledUserVariation,
		e.matchTargetedUserVariation,
		e.matchConditionedUserVariation,
		e.matchFallThroughUserVariation,
	}
	e.funcSlice = fs
	return e
}

func (e *evaluator) evaluate(flag *data.FeatureFlag, user *FBUser, event Event) (er *evalResult) {
	defer func() {
		if er.success {
			e.logger.Log(context.Background(), slog.LevelInfo, "FB Go SDK: feature flag evaluated", "user_key", user.GetKey(), "flag_key", flag.Key, "value", er.fv)
			if event != nil && flag.InsightsEnabled {
				eventFlag := er.toEventFlag()
				event.Add(eventFlag)
			}
		}
	}()
	var ok bool
	for _, f := range e.funcSlice {
		er, ok = f(flag, user)
		if ok {
			return
		}
	}
	return
}

func (e *evaluator) matchFeatureFlagDisabledUserVariation(flag *data.FeatureFlag, _ *FBUser) (*evalResult, bool) {
	if !flag.Enabled {
		return &evalResult{
			id:       flag.DisabledVariationId,
			reason:   ReasonFlagOff,
			keyName:  flag.Key,
			name:     flag.Name,
			fv:       flag.GetFlagValue(flag.DisabledVariationId),
			success:  true,
			flagType: flag.VariationType,
		}, true
	}
	return nil, false
}

func (e *evaluator) matchTargetedUserVariation(flag *data.FeatureFlag, user *FBUser) (*evalResult, bool) {
	for _, targetUser := range flag.TargetUsers {
		for _, keyId := range targetUser.KeyIds {
			if keyId == user.GetKey() {
				return &evalResult{
					id:       targetUser.VariationId,
					reason:   ReasonTargetMatch,
					keyName:  flag.Key,
					name:     flag.Name,
					fv:       flag.GetFlagValue(targetUser.VariationId),
					success:  true,
					flagType: flag.VariationType,
				}, true
			}
		}
	}
	return nil, false
}

func (e *evaluator) matchConditionedUserVariation(flag *data.FeatureFlag, user *FBUser) (*evalResult, bool) {
	var rule *data.TargetRule
	for _, targetRule := range flag.Rules {
		if e.ifUserMatchRule(user, targetRule.Conditions) {
			rule = &targetRule
			break
		}
	}
	if rule != nil {
		return getRolloutVariationValue(flag, rule.Variations, user, ReasonRuleMatch, rule.DispatchKey)
	}
	return nil, false
}

func (e *evaluator) matchFallThroughUserVariation(flag *data.FeatureFlag, user *FBUser) (*evalResult, bool) {
	ft := flag.Fallthrough
	return getRolloutVariationValue(flag, ft.Variations, user, ReasonFallthrough, ft.DispatchKey)
}
