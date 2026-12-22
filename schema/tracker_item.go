package schema

// ValidateTrackerItem checks data against the tracker item contract: nil, or a *ValidationError whose errors
// point at the faulty field.
func ValidateTrackerItem(data []byte) error {
	return Validate(ContractTrackerItem, data)
}

// ValidateTrackerStages checks data against the stage map contract: nil, or a *ValidationError whose errors
// point at the faulty stage. A state under two stages is for gungnir.TrackerStages.Check.
func ValidateTrackerStages(data []byte) error {
	return Validate(ContractTrackerStages, data)
}
