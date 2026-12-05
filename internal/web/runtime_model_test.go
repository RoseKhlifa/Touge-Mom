package web

// withTestModel marks a test runtime's model as set or not, without a real
// provider, and returns it.
func withTestModel(r *JobRuntime, configured bool) *JobRuntime {
	r.setTestModel(configured, nil)
	return r
}

func (r *JobRuntime) setTestModel(configured bool, balance *modelBalance) {
	next := &runtimeModel{configured: configured, balance: balance}
	if current := r.model.Load(); current != nil {
		next.service = current.service
	}
	r.model.Store(next)
}
