package metrics

import (
	"sort"
)

// Merge sum up samples of the same timestamp from different series
func Merge(series []Series) *Series {
	if len(series) == 0 {
		return &Series{}
	}
	// construct timestamp -> value map
	timestampMap := make(map[int64]float64)
	for _, s := range series {
		for _, sample := range s.Data {
			timestampMap[sample.Timestamp] += sample.Value
		}
	}

	// convert map to series
	merged := Series{
		Data:   make([]*Sample, 0, len(timestampMap)),
		Name:   series[0].Name,
		Labels: series[0].Labels,
	}

	for timestamp, value := range timestampMap {
		merged.Data = append(merged.Data, &Sample{Timestamp: timestamp, Value: value})
	}
	sort.Slice(merged.Data, func(i, j int) bool {
		return merged.Data[i].Timestamp < merged.Data[j].Timestamp
	})
	return &merged
}

func SumSamples(samples []*Sample) *Sample {
	if len(samples) == 0 {
		return &Sample{}
	}
	sum := 0.0
	for _, sample := range samples {
		sum += sample.Value
	}
	return &Sample{
		Value:     sum,
		Timestamp: samples[0].Timestamp,
	}
}
