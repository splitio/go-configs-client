package client

import (
	"encoding/json"

	localDtos "github.com/splitio/go-configs-client/dtos"
	"github.com/splitio/go-split-commons/v10/dtos"
	"github.com/splitio/go-split-commons/v10/engine/grammar/constants"
	"github.com/splitio/go-split-commons/v10/storage"
	"github.com/splitio/go-split-commons/v10/synchronizer"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/segment"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/split"
	"github.com/splitio/go-toolkit/v5/logging"
)

// ConfigUpdateHandler applies config-scoped IFF (immediate update) semantics to CONFIG_UPDATE
// push notifications. Unlike feature-flag updates, each config carries its own change number, so
// an IFF apply must not advance the environment-wide storage change number: doing so would make
// an unrelated, older config notification look already-applied and get silently discarded.
type ConfigUpdateHandler struct {
	splitStorage            storage.SplitStorage
	splitUpdater            split.Updater
	segmentUpdater          segment.Updater
	segmentStorage          storage.SegmentStorageConsumer
	ruleBasedSegmentStorage storage.RuleBasedSegmentStorageConsumer
	logger                  logging.LoggerInterface
}

// NewConfigUpdateHandler creates a ConfigUpdateHandler.
func NewConfigUpdateHandler(
	splitStorage storage.SplitStorage,
	splitUpdater split.Updater,
	segmentUpdater segment.Updater,
	segmentStorage storage.SegmentStorageConsumer,
	ruleBasedSegmentStorage storage.RuleBasedSegmentStorageConsumer,
	logger logging.LoggerInterface,
) *ConfigUpdateHandler {
	return &ConfigUpdateHandler{
		splitStorage:            splitStorage,
		splitUpdater:            splitUpdater,
		segmentUpdater:          segmentUpdater,
		segmentStorage:          segmentStorage,
		ruleBasedSegmentStorage: ruleBasedSegmentStorage,
		logger:                  logger,
	}
}

// Handle applies a CONFIG_UPDATE push notification.
//
// When the notification's definition can be trusted to apply immediately (IFF) — it decodes and
// converts cleanly, and the truth table below says it's safe to apply without a fetch — the
// config is written directly into storage without advancing the storage-wide change number.
// Otherwise, it falls back to fetching the affected config through the configs fetcher.
//
// Do not log the decoded definition anywhere in this method — it is config payload.
func (h *ConfigUpdateHandler) Handle(update *dtos.ConfigChangeUpdate) error {
	changeNumber := update.ChangeNumber()

	raw := update.Definition()
	if raw == nil {
		return h.fetchConfig(changeNumber, nil)
	}

	var configDTO localDtos.ConfigDTO
	if err := json.Unmarshal([]byte(*raw), &configDTO); err != nil {
		h.logger.Warning("configupdate: failed to decode config definition (changeNumber=", changeNumber, "), falling back to fetch: ", err)
		return h.fetchConfig(changeNumber, nil)
	}

	archived := configDTO.Status == archivedStatus
	var definition *dtos.SplitDTO
	if archived {
		// An archived payload carries no targeting or variants: only the name is needed to remove it.
		definition = &dtos.SplitDTO{Name: configDTO.Identifier, Status: archivedStatus, ChangeNumber: configDTO.ChangeNumber}
	} else {
		var err error
		definition, err = localDtos.ConvertConfigToDefinition(configDTO)
		if err != nil {
			h.logger.Warning("configupdate: failed to convert config definition (changeNumber=", changeNumber, "), falling back to fetch: ", err)
			return h.fetchConfig(changeNumber, nil)
		}
	}

	switch decideUpdate(update, h.splitStorage.Split(definition.Name)) {
	case updateIgnore:
		// Out-of-order or duplicate notification: discard without writing or fetching.
		return nil
	case updateFetch:
		// An update was missed: the previous change number is ahead of what we have stored.
		return h.fetchConfig(changeNumber, update.PreviousChangeNumber())
	}

	currentCN, err := h.splitStorage.ChangeNumber()
	if err != nil {
		return err
	}

	// Leave the storage-wide change number untouched: it's environment-scoped, while this
	// update is config-scoped.
	if archived {
		h.splitStorage.Update(nil, []dtos.SplitDTO{*definition}, currentCN)
		return nil
	}
	h.splitStorage.Update([]dtos.SplitDTO{*definition}, nil, currentCN)

	h.syncReferencedSegments(definition)
	h.syncReferencedRuleBasedSegments(definition)
	return nil
}

// syncReferencedSegments fetches any segment referenced by the definition's targeting rules that
// isn't already in storage, reusing the same detection the polling task uses (syncMissingSegments)
// so a config that starts referencing a segment for the first time doesn't silently evaluate
// against empty segment data. No SDK event is fired for this: the FLAG_UPDATED event already
// emitted for the config covers it.
func (h *ConfigUpdateHandler) syncReferencedSegments(definition *dtos.SplitDTO) {
	syncMissingSegments(referencedSegmentNames(definition), h.segmentUpdater, h.segmentStorage, h.logger)
}

// syncReferencedRuleBasedSegments backfills any rule-based segment referenced by the definition's
// targeting rules that isn't already in storage. There's no endpoint to fetch a single RBS by
// name, so a missing one triggers a full configs+RBS resync. That resync's result also carries
// ReferencedSegments for any segment referenced from within the newly-fetched RBS's own
// conditions or excluded-segments list (commons folds those in during fetchUntil), so it must be
// synced the same way fetch() does — a rule-based segment can itself reference regular segments.
// No SDK event is fired for any of this: the FLAG_UPDATED event already emitted for the config
// covers it.
func (h *ConfigUpdateHandler) syncReferencedRuleBasedSegments(definition *dtos.SplitDTO) {
	names := referencedRuleBasedSegmentNames(definition)
	missing := make([]string, 0, len(names))
	for _, name := range names {
		if !h.ruleBasedSegmentStorage.Contains([]string{name}) {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		return
	}

	h.logger.Debug("configupdate: fetching newly referenced rule-based segment(s): ", missing)
	result, err := h.splitUpdater.SynchronizeSplits(nil)
	if err != nil {
		h.logger.Warning("configupdate: failed to fetch rule-based segment(s) ", missing, ": ", err)
		return
	}
	if result != nil {
		syncMissingSegments(result.ReferencedSegments, h.segmentUpdater, h.segmentStorage, h.logger)
	}
}

func referencedSegmentNames(definition *dtos.SplitDTO) []string {
	var names []string
	for _, cond := range definition.Conditions {
		for _, matcher := range cond.MatcherGroup.Matchers {
			if matcher.MatcherType == constants.MatcherTypeInSegment && matcher.UserDefinedSegment != nil {
				names = append(names, matcher.UserDefinedSegment.SegmentName)
			}
		}
	}
	return names
}

func referencedRuleBasedSegmentNames(definition *dtos.SplitDTO) []string {
	var names []string
	for _, cond := range definition.Conditions {
		for _, matcher := range cond.MatcherGroup.Matchers {
			if matcher.MatcherType == constants.MatcherTypeInRuleBasedSegment && matcher.UserDefinedSegment != nil {
				names = append(names, matcher.UserDefinedSegment.SegmentName)
			}
		}
	}
	return names
}

const archivedStatus = "ARCHIVED"

type updateDecision int

const (
	updateApply updateDecision = iota
	updateIgnore
	updateFetch
)

// decideUpdate implements the IFF truth table, relative to the config's own stored change number:
//   - config not in storage: apply (the previous change number is irrelevant);
//   - pcn equals the stored change number: apply (the update chains directly onto what we have);
//   - pcn below the stored change number: ignore (stale or duplicate notification);
//   - pcn above the stored change number: an update was missed, so fetch;
//   - no pcn: apply when strictly newer than the stored change number, otherwise ignore.
func decideUpdate(update *dtos.ConfigChangeUpdate, stored *dtos.SplitDTO) updateDecision {
	if stored == nil {
		return updateApply
	}
	pcn := update.PreviousChangeNumber()
	switch {
	case pcn == nil && update.ChangeNumber() > stored.ChangeNumber:
		return updateApply
	case pcn == nil:
		return updateIgnore
	case *pcn == stored.ChangeNumber:
		return updateApply
	case *pcn < stored.ChangeNumber:
		return updateIgnore
	default:
		return updateFetch
	}
}

// fetchConfig fetches the changes for a CONFIG_UPDATE notification through the configs fetcher.
// Notifications older than the storage change number are ignored. When pcn is below the storage
// change number, the fetch starts from pcn instead, so the changes between them are not skipped.
func (h *ConfigUpdateHandler) fetchConfig(changeNumber int64, pcn *int64) error {
	currentCN, err := h.splitStorage.ChangeNumber()
	if err != nil {
		return err
	}
	if changeNumber < currentCN {
		return nil
	}
	if pcn != nil && *pcn < currentCN {
		h.splitStorage.Update(nil, nil, *pcn)
	}
	return h.fetch(changeNumber)
}

func (h *ConfigUpdateHandler) fetch(changeNumber int64) error {
	result, err := h.splitUpdater.SynchronizeSplits(&changeNumber)
	if err != nil {
		return err
	}
	if result != nil {
		syncMissingSegments(result.ReferencedSegments, h.segmentUpdater, h.segmentStorage, h.logger)
	}
	return nil
}

// configSynchronizer embeds commons' Synchronizer to satisfy the full interface, overriding
// SynchronizeConfig (CONFIG_UPDATE) and SynchronizeFeatureFlags/SynchronizeConfigs
// (SPLIT_UPDATE/RB_SEGMENT_UPDATE) — the methods commons' push pipeline dispatches to — so the
// configs SDK can supply its own handling without any registration plumbing.
type configSynchronizer struct {
	synchronizer.Synchronizer
	handler *ConfigUpdateHandler
}

// SynchronizeConfig handles a CONFIG_UPDATE notification delivered by commons' push manager.
func (c *configSynchronizer) SynchronizeConfig(update *dtos.ConfigChangeUpdate) error {
	return c.handler.Handle(update)
}

// SynchronizeFeatureFlags only exists under this name because commons' synchronizer.Synchronizer
// interface calls it that; it forwards straight to SynchronizeConfigs, which is what the configs
// SDK actually implements.
func (c *configSynchronizer) SynchronizeFeatureFlags(update *dtos.SplitChangeUpdate) error {
	return c.SynchronizeConfigs(update)
}

// SynchronizeConfigs intercepts RB_SEGMENT_UPDATE notifications before they reach commons'
// default handling. Commons' push parser unmarshals the notification's inline `d` payload into
// its own dtos.RuleBasedSegmentDTO shape. Harness's wire format for rule-based segments is
// localDtos.RuleBasedSegmentAPIDTO — identifier instead of name, conditions/excluded nested under
// "targeting" — an entirely different shape, so that unmarshal doesn't error, it silently
// produces a segment with an empty Name and no conditions, which commons' immediate-update fast
// path (processRuleBasedChangeUpdate in synchronizer/worker/split/split.go) would write straight
// into rule-based segment storage. So the notification is rebuilt from the raw decoded definition
// (also carried by the update) using our own DTO and converter, and only then handed to commons'
// fast path. If the definition is missing or can't be converted, it falls back to fetching
// through our own fetcher. Config (SPLIT_UPDATE) notifications go through the embedded
// synchronizer unchanged.
func (c *configSynchronizer) SynchronizeConfigs(update *dtos.SplitChangeUpdate) error {
	if update.UpdateType() != split.UpdateTypeRuleBasedChange {
		return c.Synchronizer.SynchronizeFeatureFlags(update)
	}

	rebuilt := c.handler.rebuildRuleBasedUpdate(update)
	if rebuilt == nil {
		return c.handler.fetch(update.ChangeNumber())
	}
	return c.Synchronizer.SynchronizeFeatureFlags(rebuilt)
}

// rebuildRuleBasedUpdate returns the RB_SEGMENT_UPDATE notification with its rule-based segment
// decoded from the raw definition using the configs wire format, or nil if that isn't possible.
func (h *ConfigUpdateHandler) rebuildRuleBasedUpdate(update *dtos.SplitChangeUpdate) *dtos.SplitChangeUpdate {
	raw := update.RawDefinition()
	if raw == nil || update.PreviousChangeNumber() == nil {
		return nil
	}

	var apiDTO localDtos.RuleBasedSegmentAPIDTO
	if err := json.Unmarshal([]byte(*raw), &apiDTO); err != nil {
		h.logger.Warning("configupdate: failed to decode rule-based segment definition (changeNumber=", update.ChangeNumber(), "), falling back to fetch: ", err)
		return nil
	}
	rbs, err := localDtos.ConvertRBSToDTO(apiDTO)
	if err != nil {
		h.logger.Warning("configupdate: failed to convert rule-based segment definition (changeNumber=", update.ChangeNumber(), "), falling back to fetch: ", err)
		return nil
	}
	// The status isn't part of RuleBasedSegmentAPIDTO and the backend doesn't send it, so commons'
	// parser leaves it empty. Keep ConvertRBSToDTO's ACTIVE default in that case: commons' fast
	// path (processRuleBasedSegmentChanges) removes any segment whose status isn't ACTIVE.
	if status := update.RuleBasedSegment().Status; status != "" {
		rbs.Status = status
	}

	return dtos.NewRuleBasedSegmentChangeUpdate(update.BaseUpdate, update.PreviousChangeNumber(), rbs)
}

var _ synchronizer.Synchronizer = (*configSynchronizer)(nil)
