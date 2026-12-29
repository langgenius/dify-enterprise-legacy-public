package dr

import (
	"context"
	"fmt"
	"hash/crc32"
	"sort"
	"strings"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/plugin/dr"
	plugincrd "github.com/langgenius/dify-enterprise/pkg/plugincrd"
)

// backfillExistingCRs scans local K8s DifyPlugin CRs and ensures database
// tables stay in sync. It runs in two phases:
//
//  1. Seq backfill (always): ensures instance_seq table reflects max sequence
//     numbers from existing CRs. This is cheap and always safe.
//  2. State/config backfill (CRC-gated): computes a CRC32 fingerprint of
//     eligible CRs and compares against the stored value. Full backfill of
//     desired_state and desired_config only runs when the CRC differs,
//     meaning plugin installs/uninstalls/reinstalls occurred since last run.
func (r *Reconciler) backfillExistingCRs(ctx context.Context) error {
	crs, err := r.informer.ListByNamespace(r.namespace)
	if err != nil {
		return fmt.Errorf("list CRs for backfill: %w", err)
	}

	seqMap := r.collectSeqMap(crs)

	// Phase 1: seq backfill — always run, cheap.
	if len(seqMap) > 0 {
		if err := r.seqRepo.BackfillEnsureMinSeq(ctx, seqMap); err != nil {
			return fmt.Errorf("backfill seq: %w", err)
		}
	}

	// Determine whether this cluster has completed initial bootstrap.
	bootstrapped, err := r.heartbeatRepo.IsBootstrapped(ctx, r.clusterID)
	if err != nil {
		return fmt.Errorf("check bootstrapped: %w", err)
	}

	// State/config candidates:
	// - First bootstrap: include DR-managed CRs to fully reconstruct DB state.
	// - After bootstrap: keep existing behavior and skip DR-managed CRs.
	stateCandidates := r.classifyAll(crs, !bootstrapped)
	// CRC must use a stable eligibility definition across restarts.
	crcCandidates := r.classifyAll(crs, false)

	// Phase 2: state/config backfill — CRC-gated.
	currentCRC := computeCRC(crcCandidates)
	storedCRC, err := r.heartbeatRepo.GetBackfillCRC(ctx, r.clusterID)
	if err != nil {
		return fmt.Errorf("get backfill CRC: %w", err)
	}

	if bootstrapped && currentCRC == storedCRC {
		r.logger.Info("backfill CRC match, skipping full backfill",
			"crc", currentCRC,
			"state_candidates", len(stateCandidates),
			"crc_candidates", len(crcCandidates),
		)
		return nil
	}

	r.logger.Info("starting full CR backfill",
		"total_crs", len(crs),
		"state_candidates", len(stateCandidates),
		"crc_candidates", len(crcCandidates),
		"current_crc", currentCRC,
		"stored_crc", storedCRC,
		"bootstrapped", bootstrapped,
	)

	var (
		stateBatch    []dr.BackfillStateInput
		configBatch   []dr.ConfigBatchInput
		backfilled    int
		mismatchCount int
	)

	flush := func() error {
		if len(stateBatch) == 0 {
			return nil
		}
		mismatched, err := r.stateRepo.BackfillUpsertBatch(ctx, stateBatch)
		mismatchCount += mismatched
		if err != nil {
			return fmt.Errorf("backfill state batch: %w", err)
		}
		if err := r.configRepo.CreateIfAbsentBatch(ctx, configBatch); err != nil {
			return fmt.Errorf("backfill config batch: %w", err)
		}
		backfilled += len(stateBatch)
		stateBatch = stateBatch[:0]
		configBatch = configBatch[:0]
		return nil
	}

	for i, e := range stateCandidates {
		if ctx.Err() != nil {
			return ctx.Err()
		}

		stateBatch = append(stateBatch, e.state)
		configBatch = append(configBatch, e.config)

		if len(stateBatch) >= backfillBatchSize {
			if err := flush(); err != nil {
				return err
			}
		}

		if (i+1)%backfillProgressInterval == 0 {
			r.logger.Info("backfill progress",
				"processed", i+1,
				"backfilled", backfilled+len(stateBatch),
			)
		}
	}

	if err := flush(); err != nil {
		return err
	}

	r.logger.Info("backfill completed",
		"total", len(crs),
		"backfilled", backfilled,
		"skipped", len(crs)-len(stateCandidates),
		"mismatched", mismatchCount,
		"plugin_ids_with_seq", len(seqMap),
	)

	if mismatchCount > 0 {
		r.logger.Warn("backfill: skipping CRC update due to identity mismatches — will retry on next restart",
			"mismatch_count", mismatchCount,
		)
		return nil
	}

	if err := r.heartbeatRepo.UpdateBackfillMeta(ctx, r.clusterID, currentCRC); err != nil {
		return fmt.Errorf("update backfill meta: %w", err)
	}

	return nil
}

// eligibleCR holds the classified state and config inputs for a single eligible CR.
type eligibleCR struct {
	state  dr.BackfillStateInput
	config dr.ConfigBatchInput
}

// classifyAll iterates all CRs and returns CRs eligible for state/config backfill.
// includeManagedBy controls whether DR-managed CRs are considered eligible.
func (r *Reconciler) classifyAll(crs []*plugincrdv1.DifyPlugin, includeManagedBy bool) []eligibleCR {
	var eligible []eligibleCR

	for _, cr := range crs {
		stateInput, configInput, ok := r.classifyCR(cr, includeManagedBy)
		if !ok {
			continue
		}

		eligible = append(eligible, eligibleCR{state: stateInput, config: configInput})
	}

	return eligible
}

// collectSeqMap computes pluginID -> max instance sequence from existing CRs.
// It is intentionally broader than classifyCR: any k8s CR with pluginId occupies
// an instance name and must be reflected in plugin_instance_seq.
func (r *Reconciler) collectSeqMap(crs []*plugincrdv1.DifyPlugin) map[string]int64 {
	seqMap := make(map[string]int64)
	for _, cr := range crs {
		pluginID, ok := extractSeqPluginID(cr)
		if !ok {
			continue
		}
		seq := dr.ParseInstanceSeq(cr.Name, pluginID)
		if seq > seqMap[pluginID] {
			seqMap[pluginID] = seq
		}
	}
	return seqMap
}

func extractSeqPluginID(cr *plugincrdv1.DifyPlugin) (string, bool) {
	labels := cr.Labels
	if labels[plugincrd.LabelKeyRunner] != plugincrdv1.RunnerK8s {
		return "", false
	}
	pluginID := labels[plugincrd.LabelKeyPluginId]
	if pluginID == "" {
		return "", false
	}
	return pluginID, true
}

// computeCRC builds a deterministic CRC32 fingerprint from sorted
// "instanceName:pluginUID" pairs of eligible CRs.
func computeCRC(eligible []eligibleCR) uint32 {
	if len(eligible) == 0 {
		return 0
	}

	pairs := make([]string, len(eligible))
	for i, e := range eligible {
		pairs[i] = e.state.InstanceName + ":" + e.state.PluginUID
	}
	sort.Strings(pairs)

	return crc32.ChecksumIEEE([]byte(strings.Join(pairs, "\n")))
}

// classifyCR extracts backfill inputs from a CR. Returns the state input,
// config input, and true if the CR is eligible for backfill.
func (r *Reconciler) classifyCR(cr *plugincrdv1.DifyPlugin, includeManagedBy bool) (dr.BackfillStateInput, dr.ConfigBatchInput, bool) {
	labels := cr.Labels
	annotations := cr.Annotations
	var zero dr.BackfillStateInput
	var zeroCfg dr.ConfigBatchInput

	// Skip non-K8s runner plugins.
	if labels[plugincrd.LabelKeyRunner] != plugincrdv1.RunnerK8s {
		return zero, zeroCfg, false
	}

	// Optionally skip CRs already managed by the DR reconciler.
	if !includeManagedBy && annotations[plugincrd.AnnoKeyManagedBy] == plugincrd.ManagedByDRReconciler {
		return zero, zeroCfg, false
	}

	// Skip build-failed CRs.
	if cr.Status.State == plugincrdv1.PluginStateBuildFailed {
		return zero, zeroCfg, false
	}

	// Require pluginId label and plugin-unique-identifier annotation.
	pluginID := labels[plugincrd.LabelKeyPluginId]
	pluginUID := annotations[plugincrd.AnnoKeyPluginUniqueIdentifier]
	if pluginID == "" || pluginUID == "" {
		return zero, zeroCfg, false
	}

	builder := labels[plugincrd.LabelKeyBuilder]
	displayName := labels[plugincrd.LabelKeyPluginDisplayName]

	// Determine imageRef: nil if still building, else from spec.
	var imageRef *string
	switch cr.Status.State {
	case plugincrdv1.PluginStateInit, plugincrdv1.PluginStateBuilding, plugincrdv1.PluginStateCreating:
		// Image not ready yet.
	default:
		if img := cr.Spec.Runner.K8sPod.Image; img != "" {
			imageRef = &img
		}
	}

	stateInput := dr.BackfillStateInput{
		InsertStateInput: dr.InsertStateInput{
			InstanceName: cr.Name,
			PluginUID:    pluginUID,
			PluginID:     pluginID,
			DisplayName:  displayName,
			Builder:      builder,
		},
		ImageRef: imageRef,
	}

	envJSON := dr.EncodeEnvJSON(cr.Spec.Runner.K8sPod.Env)
	resourceJSON := dr.EncodeResourceJSON(cr.Spec.Resources)
	replica := cr.Spec.Runner.K8sPod.Replica
	if replica <= 0 {
		replica = 1
	}

	configInput := dr.ConfigBatchInput{
		InstanceName: cr.Name,
		PluginUID:    pluginUID,
		EnvJSON:      envJSON,
		ResourceJSON: resourceJSON,
		Replica:      replica,
	}

	return stateInput, configInput, true
}
