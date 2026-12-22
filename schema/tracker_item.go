package schema

// ValidateTrackerItem checks data against the tracker item contract: nil, or a *ValidationError whose errors
// point at the faulty field.
func ValidateTrackerItem(data []byte) error {
	return Validate(ContractTrackerItem, data)
}
