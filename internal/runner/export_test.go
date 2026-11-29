package runner

// The crash harness blocks immediately after an actual catalog commit. This
// hook exists only in the Go test binary.
func (m *Manager) ObserveCheckpointForTest(f func(string)) { m.checkpoint = f }
