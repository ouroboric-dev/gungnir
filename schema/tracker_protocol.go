package schema

import (
	"bytes"
	"errors"
	"fmt"
	"sync"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

var trackerRequestSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	return compile("tracker-protocol.schema.json#/$defs/request")
})

// ValidateTrackerRequest checks data against the request of the tracker adapter protocol: nil, or a
// *ValidationError whose errors point at the faulty field.
func ValidateTrackerRequest(data []byte) error {
	s, err := trackerRequestSchema()
	if err != nil {
		return fmt.Errorf("%s: %w", ContractTrackerProtocol, err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return &ValidationError{Contract: ContractTrackerProtocol, Errors: []string{"(document) is not one JSON document: " + err.Error()}}
	}
	if err := s.Validate(doc); err != nil {
		var ve *jsonschema.ValidationError
		if !errors.As(err, &ve) {
			return fmt.Errorf("%s: %w", ContractTrackerProtocol, err)
		}
		return &ValidationError{Contract: ContractTrackerProtocol, Errors: pointers(ve)}
	}
	return nil
}

var trackerAnswerSchema = sync.OnceValues(func() (*jsonschema.Schema, error) {
	return compile("tracker-protocol.schema.json#/$defs/answer")
})

// ValidateTrackerAnswer checks data against the answer of the tracker adapter protocol: nil, or a
// *ValidationError whose errors point at the faulty field.
func ValidateTrackerAnswer(data []byte) error {
	s, err := trackerAnswerSchema()
	if err != nil {
		return fmt.Errorf("%s: %w", ContractTrackerProtocol, err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return &ValidationError{Contract: ContractTrackerProtocol, Errors: []string{"(document) is not one JSON document: " + err.Error()}}
	}
	if err := s.Validate(doc); err != nil {
		var ve *jsonschema.ValidationError
		if !errors.As(err, &ve) {
			return fmt.Errorf("%s: %w", ContractTrackerProtocol, err)
		}
		return &ValidationError{Contract: ContractTrackerProtocol, Errors: pointers(ve)}
	}
	return nil
}
