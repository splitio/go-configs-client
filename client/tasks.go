package client

import (
	"github.com/splitio/go-split-commons/v10/storage"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/segment"
	"github.com/splitio/go-split-commons/v10/synchronizer/worker/split"
	"github.com/splitio/go-toolkit/v5/asynctask"
	"github.com/splitio/go-toolkit/v5/logging"
)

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
		// Fetch configs and RBS
		result, err := configFetcher.SynchronizeSplits(nil)
		if err != nil {
			return err
		}

		// If there are no referenced segments or they're all already synced, we're done
		if result == nil || len(result.ReferencedSegments) == 0 {
			return nil
		}

		// Check which segments need to be fetched (not already in storage)
		segmentsToFetch := []string{}
		for _, segmentName := range result.ReferencedSegments {
			// Check if segment already exists in storage
			exists, _ := segmentStorage.SegmentContainsKey(segmentName, "")
			if !exists {
				// Segment doesn't exist, need to fetch it
				segmentsToFetch = append(segmentsToFetch, segmentName)
			}
		}

		if len(segmentsToFetch) == 0 {
			logger.Debug("All referenced segments already in storage")
			return nil
		}

		logger.Debug("Fetching new segments referenced by RBS: ", segmentsToFetch)

		// Synchronize each new segment
		for _, segmentName := range segmentsToFetch {
			_, syncErr := segmentUpdater.SynchronizeSegment(segmentName, nil)
			if syncErr != nil {
				logger.Warning("Failed to sync segment ", segmentName, ": ", syncErr)
				// Continue with other segments even if one fails
			}
		}

		return nil
	}

	return asynctask.NewAsyncTask("UpdateConfigs", update, period, nil, nil, logger)
}
