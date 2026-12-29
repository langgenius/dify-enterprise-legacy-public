package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/langgenius/dify-enterprise/pkg/appdeploy"
)

type envTestCipher struct{}

func (envTestCipher) Encrypt(_ context.Context, plaintext []byte) ([]byte, error) {
	return []byte("enc:" + string(plaintext)), nil
}

func (envTestCipher) Decrypt(_ context.Context, ciphertext []byte) ([]byte, error) {
	return nil, fmt.Errorf("unexpected decrypt: %s", ciphertext)
}

func newEnvSnapshotBuilder() envSnapshotBuilder {
	return envSnapshotBuilder{
		cipher: envTestCipher{},
		now:    func() time.Time { return time.Unix(1700000000, 0).UTC() },
	}
}

func scopedInput(templateID, key, value string, source appdeploy.EnvVarValueSource) EnvVarInput {
	return EnvVarInput{Key: key, Value: json.RawMessage(strconv.Quote(value)), ValueSource: source, templateID: templateID}
}

func scopedRawInput(templateID, key, value string, source appdeploy.EnvVarValueSource) EnvVarInput {
	return EnvVarInput{Key: key, Value: json.RawMessage(value), ValueSource: source, templateID: templateID}
}

func TestEnvSnapshotBuilder_IsolatesSameKeyByWorkflowScope(t *testing.T) {
	b := newEnvSnapshotBuilder()
	rows, err := b.build(t.Context(), uuid.New(), []envSlot{
		{Key: "REGION", ValueType: appdeploy.EnvVarValueTypeString},
		{TemplateID: "child", Key: "REGION", ValueType: appdeploy.EnvVarValueTypeString},
	}, []EnvVarInput{
		scopedInput(rootTemplateID, "REGION", "root", appdeploy.EnvVarValueSourceCustom),
		scopedInput("child", "REGION", "child", appdeploy.EnvVarValueSourceCustom),
	}, nil, nil)

	require.NoError(t, err)
	require.Equal(t, rootTemplateID, rows[0].TemplateID)
	require.Equal(t, "root", rows[0].PlaintextValue)
	require.Equal(t, "child", rows[1].TemplateID)
	require.Equal(t, "child", rows[1].PlaintextValue)
}

func TestEnvSnapshotBuilder_ResolvesAllSourcesPerScope(t *testing.T) {
	b := newEnvSnapshotBuilder()
	revisionID := uuid.New()
	last := &RevisionEnvValue{
		TemplateID:     "old-child",
		Key:            "TOKEN",
		ValueType:      appdeploy.EnvVarValueTypeSecret,
		EncryptedValue: []byte("enc:old"),
		MaskedValue:    "********************",
	}
	configuredKey := envValueKey{TemplateID: "configured-child", Key: "REGION"}
	lastKey := envValueKey{TemplateID: "last-child", Key: "TOKEN"}

	rows, err := b.build(t.Context(), revisionID, []envSlot{
		{Key: "PLAIN", ValueType: appdeploy.EnvVarValueTypeString},
		{TemplateID: configuredKey.TemplateID, Key: configuredKey.Key, ValueType: appdeploy.EnvVarValueTypeString},
		{TemplateID: lastKey.TemplateID, Key: lastKey.Key, ValueType: appdeploy.EnvVarValueTypeSecret},
	}, []EnvVarInput{
		scopedInput(rootTemplateID, "PLAIN", "hello", appdeploy.EnvVarValueSourceCustom),
		{Key: configuredKey.Key, ValueSource: appdeploy.EnvVarValueSourceConfigured, templateID: configuredKey.TemplateID},
		{Key: lastKey.Key, ValueSource: appdeploy.EnvVarValueSourceLastDeployed, templateID: lastKey.TemplateID},
	}, map[envValueKey]string{configuredKey: "us-east"}, map[envValueKey]*RevisionEnvValue{lastKey: last})

	require.NoError(t, err)
	require.Equal(t, "hello", rows[0].PlaintextValue)
	require.Equal(t, "us-east", rows[1].PlaintextValue)
	require.Equal(t, lastKey.TemplateID, rows[2].TemplateID)
	require.Equal(t, []byte("enc:old"), rows[2].EncryptedValue)
	require.Equal(t, appdeploy.EnvVarValueSourceLastDeployed, rows[2].ValueSource)
}

func TestEnvSnapshotBuilder_RejectsUndeclaredDuplicateMissingAndTypeDrift(t *testing.T) {
	b := newEnvSnapshotBuilder()
	slots := []envSlot{{TemplateID: "child", Key: "A", ValueType: appdeploy.EnvVarValueTypeString}}

	_, err := b.build(t.Context(), uuid.New(), slots, []EnvVarInput{
		scopedInput(rootTemplateID, "A", "x", appdeploy.EnvVarValueSourceCustom),
	}, nil, nil)
	require.ErrorIs(t, err, ErrInvalidArgument)

	_, err = b.build(t.Context(), uuid.New(), slots, []EnvVarInput{
		scopedInput("child", "A", "x", appdeploy.EnvVarValueSourceCustom),
		scopedInput("child", "A", "y", appdeploy.EnvVarValueSourceCustom),
	}, nil, nil)
	require.ErrorIs(t, err, ErrInvalidArgument)

	_, err = b.build(t.Context(), uuid.New(), slots, nil, nil, nil)
	require.ErrorIs(t, err, ErrSlotUnsatisfied)

	key := envValueKey{TemplateID: "child", Key: "A"}
	_, err = b.build(t.Context(), uuid.New(), slots, []EnvVarInput{
		{Key: "A", ValueSource: appdeploy.EnvVarValueSourceLastDeployed, templateID: "child"},
	}, nil, map[envValueKey]*RevisionEnvValue{key: {TemplateID: "child", Key: "A", ValueType: appdeploy.EnvVarValueTypeSecret}})
	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestEnvSnapshotBuilder_RejectsStoredSourceValuesAndMaskedCustomSecret(t *testing.T) {
	b := newEnvSnapshotBuilder()
	key := envValueKey{Key: "TOKEN"}
	slots := []envSlot{{Key: key.Key, ValueType: appdeploy.EnvVarValueTypeSecret}}
	prior := &RevisionEnvValue{Key: key.Key, ValueType: appdeploy.EnvVarValueTypeSecret, MaskedValue: "sk-old************en"}
	configured := map[envValueKey]string{key: "sk-configured-secret"}
	last := map[envValueKey]*RevisionEnvValue{key: prior}

	for _, source := range []appdeploy.EnvVarValueSource{appdeploy.EnvVarValueSourceConfigured, appdeploy.EnvVarValueSourceLastDeployed} {
		_, err := b.build(t.Context(), uuid.New(), slots, []EnvVarInput{
			scopedInput(rootTemplateID, key.Key, "must-not-be-carried", source),
		}, configured, last)
		require.ErrorIs(t, err, ErrInvalidArgument, source)
	}

	for _, masked := range []string{
		displayEnvValue(appdeploy.EnvVarValueTypeSecret, configured[key]),
		prior.MaskedValue,
		"********************",
	} {
		_, err := b.build(t.Context(), uuid.New(), slots, []EnvVarInput{
			scopedInput(rootTemplateID, key.Key, masked, appdeploy.EnvVarValueSourceCustom),
		}, configured, last)
		require.ErrorIs(t, err, ErrInvalidArgument, masked)
	}
}

func TestEnvSnapshotBuilder_ValidatesCustomValueShape(t *testing.T) {
	b := newEnvSnapshotBuilder()
	tests := []struct {
		name      string
		valueType appdeploy.EnvVarValueType
		value     json.RawMessage
		want      string
		wantErr   bool
	}{
		{name: "number", valueType: appdeploy.EnvVarValueTypeNumber, value: json.RawMessage(`2`), want: "2"},
		{name: "number string", valueType: appdeploy.EnvVarValueTypeNumber, value: json.RawMessage(`"2"`), wantErr: true},
		{name: "number empty string", valueType: appdeploy.EnvVarValueTypeNumber, value: json.RawMessage(`""`), wantErr: true},
		{name: "string", valueType: appdeploy.EnvVarValueTypeString, value: json.RawMessage(`"value"`), want: "value"},
		{name: "empty string", valueType: appdeploy.EnvVarValueTypeString, value: json.RawMessage(`""`)},
		{name: "string number", valueType: appdeploy.EnvVarValueTypeString, value: json.RawMessage(`2`), wantErr: true},
		{name: "secret empty string", valueType: appdeploy.EnvVarValueTypeSecret, value: json.RawMessage(`""`)},
		{name: "llm string", valueType: appdeploy.EnvVarValueTypeLLM, value: json.RawMessage(`"gpt-5.4"`), wantErr: true},
		{name: "llm missing", valueType: appdeploy.EnvVarValueTypeLLM, wantErr: true},
		{name: "missing", valueType: appdeploy.EnvVarValueTypeString, wantErr: true},
		{name: "null", valueType: appdeploy.EnvVarValueTypeString, value: json.RawMessage(`null`), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, err := b.build(t.Context(), uuid.New(), []envSlot{{Key: "VALUE", ValueType: tt.valueType}}, []EnvVarInput{{
				Key:         "VALUE",
				Value:       tt.value,
				ValueSource: appdeploy.EnvVarValueSourceCustom,
			}}, nil, nil)
			if tt.wantErr {
				require.ErrorIs(t, err, ErrInvalidArgument)
				return
			}
			require.NoError(t, err)
			if tt.valueType == appdeploy.EnvVarValueTypeSecret {
				require.Equal(t, []byte("enc:"+tt.want), rows[0].EncryptedValue)
			} else {
				require.Equal(t, tt.want, rows[0].PlaintextValue)
			}
		})
	}
}

func TestEnvSnapshotBuilder_RejectsValuesForConfiguredAndLastDeployedSources(t *testing.T) {
	b := newEnvSnapshotBuilder()
	key := envValueKey{Key: "VALUE"}
	slots := []envSlot{{Key: key.Key, ValueType: appdeploy.EnvVarValueTypeString}}
	configured := map[envValueKey]string{key: "configured"}
	last := map[envValueKey]*RevisionEnvValue{key: {Key: key.Key, ValueType: appdeploy.EnvVarValueTypeString, PlaintextValue: "last"}}

	for _, source := range []appdeploy.EnvVarValueSource{appdeploy.EnvVarValueSourceConfigured, appdeploy.EnvVarValueSourceLastDeployed} {
		_, err := b.build(t.Context(), uuid.New(), slots, []EnvVarInput{{
			Key:         key.Key,
			Value:       json.RawMessage(`""`),
			ValueSource: source,
		}}, configured, last)
		require.ErrorIs(t, err, ErrInvalidArgument, source)
	}
}

func TestEnvSnapshotBuilder_RejectsInvalidStoredNumberValues(t *testing.T) {
	b := newEnvSnapshotBuilder()
	key := envValueKey{Key: "PORT"}
	slots := []envSlot{{Key: key.Key, ValueType: appdeploy.EnvVarValueTypeNumber}}

	_, err := b.build(t.Context(), uuid.New(), slots, []EnvVarInput{{
		Key:         key.Key,
		ValueSource: appdeploy.EnvVarValueSourceConfigured,
	}}, map[envValueKey]string{key: ""}, nil)
	require.ErrorIs(t, err, ErrInvalidArgument)

	_, err = b.build(t.Context(), uuid.New(), slots, []EnvVarInput{{
		Key:         key.Key,
		ValueSource: appdeploy.EnvVarValueSourceLastDeployed,
	}}, nil, map[envValueKey]*RevisionEnvValue{key: {
		Key:            key.Key,
		ValueType:      appdeploy.EnvVarValueTypeNumber,
		PlaintextValue: "",
	}})
	require.ErrorIs(t, err, ErrInvalidArgument)
}

func TestEnvSnapshotBuilder_CanonicalizesLLMValue(t *testing.T) {
	b := newEnvSnapshotBuilder()
	rows, err := b.build(t.Context(), uuid.New(), []envSlot{{Key: "MODEL", ValueType: appdeploy.EnvVarValueTypeLLM}}, []EnvVarInput{
		scopedRawInput(rootTemplateID, "MODEL", `{"name":"gpt-5.4","completion_params":{"temperature":0.5},"provider":"langgenius/openai/openai","mode":"chat"}`, appdeploy.EnvVarValueSourceCustom),
	}, nil, nil)

	require.NoError(t, err)
	require.Equal(t, `{"provider":"langgenius/openai/openai","name":"gpt-5.4","mode":"chat","completion_params":{"temperature":0.5}}`, rows[0].PlaintextValue)
}

func TestEnvSnapshotBuilder_PreservesLLMCompletionParamsSemantics(t *testing.T) {
	b := newEnvSnapshotBuilder()
	slots := []envSlot{{Key: "MODEL", ValueType: appdeploy.EnvVarValueTypeLLM}}
	values := map[string]string{
		`{"provider":"openai","name":"gpt","mode":"chat"}`:                          `{"provider":"openai","name":"gpt","mode":"chat","completion_params":null}`,
		`{"provider":"openai","name":"gpt","mode":"chat","completion_params":null}`: `{"provider":"openai","name":"gpt","mode":"chat","completion_params":null}`,
		`{"provider":"openai","name":"gpt","mode":"chat","completion_params":{}}`:   `{"provider":"openai","name":"gpt","mode":"chat","completion_params":{}}`,
	}
	for value, want := range values {
		rows, err := b.build(t.Context(), uuid.New(), slots, []EnvVarInput{
			scopedRawInput(rootTemplateID, "MODEL", value, appdeploy.EnvVarValueSourceCustom),
		}, nil, nil)
		require.NoError(t, err, value)
		require.Equal(t, want, rows[0].PlaintextValue, value)
	}
}

func TestEnvSnapshotBuilder_RejectsInvalidLLMValues(t *testing.T) {
	b := newEnvSnapshotBuilder()
	slots := []envSlot{{Key: "MODEL", ValueType: appdeploy.EnvVarValueTypeLLM}}
	values := []string{
		`not-json`,
		`{"provider":"","name":"gpt","mode":"chat","completion_params":{}}`,
		`{"provider":"openai","name":"gpt","mode":"embedding","completion_params":{}}`,
		`{"provider":"openai","name":"gpt","mode":"chat","completion_params":[]}`,
		`{"provider":"openai","name":"gpt","mode":"chat","completion_params":{},"unknown":true}`,
	}
	for _, value := range values {
		_, err := b.build(t.Context(), uuid.New(), slots, []EnvVarInput{
			scopedRawInput(rootTemplateID, "MODEL", value, appdeploy.EnvVarValueSourceCustom),
		}, nil, nil)
		require.ErrorIs(t, err, ErrInvalidArgument, value)
	}
}
