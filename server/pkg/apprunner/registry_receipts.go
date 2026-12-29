package apprunner

import (
	"sort"
	"strconv"

	"github.com/langgenius/dify-enterprise/pkg/enterpriseclient"
)

type queuedPreparationReceipt struct {
	sequence uint64
	result   enterpriseclient.PreparationReceipt
}

type receiptBatchSnapshot struct {
	results             enterpriseclient.RunnerReceiptBatch
	preparationSequence map[string]uint64
}

// receiptQueue carries no lock of its own: every method requires the caller to
// hold deploymentRegistry.mu, so a queued receipt is atomic with the registry
// mutation that produced it.
type receiptQueue struct {
	preparations map[string]queuedPreparationReceipt
	sequence     uint64
}

func newReceiptQueue() receiptQueue {
	return receiptQueue{
		preparations: make(map[string]queuedPreparationReceipt),
	}
}

func (q *receiptQueue) queuePreparation(result enterpriseclient.PreparationReceipt) {
	q.sequence++
	q.preparations[preparationReceiptKey(result)] = queuedPreparationReceipt{
		sequence: q.sequence,
		result:   result,
	}
}

func (q *receiptQueue) pending() receiptBatchSnapshot {
	preparationKeys := make([]string, 0, len(q.preparations))
	for key := range q.preparations {
		preparationKeys = append(preparationKeys, key)
	}
	sort.Strings(preparationKeys)
	batch := receiptBatchSnapshot{
		results: enterpriseclient.RunnerReceiptBatch{
			Preparations: make([]enterpriseclient.PreparationReceipt, 0, len(preparationKeys)),
		},
		preparationSequence: make(map[string]uint64, len(preparationKeys)),
	}
	for _, key := range preparationKeys {
		queued := q.preparations[key]
		batch.results.Preparations = append(batch.results.Preparations, queued.result)
		batch.preparationSequence[key] = queued.sequence
	}
	return batch
}

func (q *receiptQueue) confirm(batch receiptBatchSnapshot) {
	for key, sequence := range batch.preparationSequence {
		if current, ok := q.preparations[key]; ok && current.sequence == sequence {
			delete(q.preparations, key)
		}
	}
}

func (r *deploymentRegistry) QueuePreparationReceipt(result enterpriseclient.PreparationReceipt) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.results.queuePreparation(result)
}

func (r *deploymentRegistry) SnapshotReceipts() receiptBatchSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.results.pending()
}

func (r *deploymentRegistry) AcknowledgeReceipts(batch receiptBatchSnapshot) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.results.confirm(batch)
}

func preparationReceiptKey(result enterpriseclient.PreparationReceipt) string {
	return result.Revision.DeploymentID + ":" +
		result.Revision.RevisionID + ":" +
		strconv.FormatInt(result.Revision.Generation, 10)
}
