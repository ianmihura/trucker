package bot

// NewBrain returns a SemiOptimalBrain. All bots use the same strategy.
func NewBrain() Brain {
	return NewSemiOptimalBrain()
}


