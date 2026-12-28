package bot

// NewBrain returns a TightBrain. All bots use the same strategy.
func NewBrain() Brain {
	return NewTightBrain()
}


