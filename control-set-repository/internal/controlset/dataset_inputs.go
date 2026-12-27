package controlset

import (
	"encoding/json"
	"errors"
)

// AssembleDatasetInputs keeps the caller's order and requires each input
// publication to contain precisely the canonical dataset it identifies.
func AssembleDatasetInputs(identities []Identity, inputs [][]byte, limit int64) ([]byte, error) {
	if len(inputs) != len(identities) || len(inputs) == 0 {
		return nil, errors.New("missing dataset inputs")
	}
	combined := datasetsPayload{SchemaVersion: DatasetSchema}
	seen := make(map[Identity]bool)
	for i, data := range inputs {
		var payload datasetsPayload
		if err := DecodeStrict(data, &payload); err != nil {
			return nil, err
		}
		id := identities[i]
		if payload.SchemaVersion != DatasetSchema || len(payload.Datasets) != 1 || payload.Datasets[0].Identity != id || seen[id] {
			return nil, errors.New("dataset identity or payload conflicts with publication inputs")
		}
		seen[id] = true
		combined.Datasets = append(combined.Datasets, payload.Datasets[0])
	}
	if len(inputs) == 1 {
		return inputs[0], nil
	}
	data, err := json.Marshal(combined)
	if err == nil && int64(len(data)) > limit {
		return nil, errors.New("assembled dataset exceeds repository limit")
	}
	return data, err
}

// ValidateDatasetCounts checks the independently observable manifest claims
// without consulting the membership artifact.
func ValidateDatasetCounts(data []byte, id Identity, authority, sourceA, sourceB string, a, b, aliases uint64, programme, value string) error {
	var payload datasetsPayload
	if err := DecodeStrict(data, &payload); err != nil || payload.SchemaVersion != DatasetSchema || len(payload.Datasets) != 1 || payload.Datasets[0].Identity != id {
		return errors.New("canonical dataset representation differs from manifest")
	}
	records := payload.Datasets[0].Records
	if uint64(len(records)) != a+b {
		return errors.New("canonical record count differs from manifest")
	}
	for i, row := range records {
		source := sourceA
		if uint64(i) >= a {
			source = sourceB
		}
		if row.SourceIdentity.Authority != authority || row.SourceIdentity.Source != source || uint64(len(row.Names)) != 1+aliases {
			return errors.New("canonical source or alias counts differ from manifest")
		}
		if len(row.Designations) != 1 || row.Designations[0] != (designation{Programme: programme, Value: value}) {
			return errors.New("canonical designation differs from manifest")
		}
	}
	return nil
}
