package client

import (
	"github.com/splitio/go-split-commons/v10/storage"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/segment"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/split"
	"github.com/splitio/go-toolkit/v5/asynctask"
	"github.com/splitio/go-toolkit/v5/logging"
)

// refreshConfigsAndSegments fetches configs and RBS, then syncs any segments referenced by
// updated rule-based segments that aren't already in storage. Shared by the polling task and
// the CONFIG_UPDATE push handler so both refresh paths behave identically.
func refreshConfigsAndSegments(
	configFetcher split.Updater,
	segmentUpdater segment.Updater,
	segmentStorage storage.SegmentStorageConsumer,
	logger logging.LoggerInterface,
) error {
	// Fetch configs and RBS
	result, err := configFetcher.SynchronizeSplits(nil)
	if err != nil {
		return err
	}
	if result == nil {
		return nil
	}

	syncMissingSegments(result.ReferencedSegments, segmentUpdater, segmentStorage, logger)
	return nil
}

// syncMissingSegments fetches every name in names that isn't yet present in segmentStorage,
// continuing past individual failures so one bad fetch doesn't block the rest. No SDK event is
// fired for these fetches; the FLAG_UPDATED event already emitted for the triggering config or
// feature-flag update covers it.
func syncMissingSegments(
	names []string,
	segmentUpdater segment.Updater,
	segmentStorage storage.SegmentStorageConsumer,
	logger logging.LoggerInterface,
) {
	segmentsToFetch := make([]string, 0, len(names))
	for _, segmentName := range names {
		// -1 means never fetched (MMSegmentStorage returns -1 when segment is absent)
		cn, _ := segmentStorage.ChangeNumber(segmentName)
		if cn == -1 {
			segmentsToFetch = append(segmentsToFetch, segmentName)
		}
	}

	if len(segmentsToFetch) == 0 {
		logger.Debug("All referenced segments already in storage")
		return
	}

	logger.Debug("Fetching new segments: ", segmentsToFetch)

	// Synchronize each new segment
	for _, segmentName := range segmentsToFetch {
		_, syncErr := segmentUpdater.SynchronizeSegment(segmentName, nil)
		if syncErr != nil {
			logger.Warning("Failed to sync segment ", segmentName, ": ", syncErr)
			// Continue with other segments even if one fails
		}
	}
}

// NewFetchConfigsWithSegmentsTask creates a configs fetching task that also syncs segments
// referenced by updated rule-based segments
func NewFetchConfigsWithSegmentsTask(
	configFetcher split.Updater,
	segmentUpdater segment.Updater,
	segmentStorage storage.SegmentStorageConsumer,
	period int,
	logger logging.LoggerInterface,
) *asynctask.AsyncTask {
	update := func(logger logging.LoggerInterface) error {
		return refreshConfigsAndSegments(configFetcher, segmentUpdater, segmentStorage, logger)
	}

	return asynctask.NewAsyncTask("UpdateConfigs", update, period, nil, nil, logger)
}
