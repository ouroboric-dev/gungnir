package schema

import (
	"errors"
	"fmt"
	"sync"
	"time"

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
	doc, err := readJSON(data)
	if err != nil {
		return &ValidationError{Contract: ContractTrackerProtocol, Errors: documentErrors(err)}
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
// *ValidationError whose errors point at the faulty field. An as_of must also be a time that exists, which the
// schema's pattern alone cannot say.
func ValidateTrackerAnswer(data []byte) error {
	s, err := trackerAnswerSchema()
	if err != nil {
		return fmt.Errorf("%s: %w", ContractTrackerProtocol, err)
	}
	doc, err := readJSON(data)
	if err != nil {
		return &ValidationError{Contract: ContractTrackerProtocol, Errors: documentErrors(err)}
	}
	if err := s.Validate(doc); err != nil {
		var ve *jsonschema.ValidationError
		if !errors.As(err, &ve) {
			return fmt.Errorf("%s: %w", ContractTrackerProtocol, err)
		}
		return &ValidationError{Contract: ContractTrackerProtocol, Errors: pointers(ve)}
	}
	// The schema accepted doc, so it is an object and an as_of in it is a text.
	if m, ok := doc.(map[string]any); ok {
		if asOf, ok := m["as_of"].(string); ok {
			if _, err := time.Parse(time.RFC3339, asOf); err != nil {
				return &ValidationError{Contract: ContractTrackerProtocol, Errors: []string{"/as_of: is no time that exists"}}
			}
		}
	}
	return nil
}
