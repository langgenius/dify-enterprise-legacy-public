package worker

func newPoolWithFactory(cfg Config, factory workerFactory) *Pool {
	return newPoolWithFactoryAndMetrics(cfg, factory, newWorkerMetrics())
}

func newPoolWithFactoryAndMetrics(cfg Config, factory workerFactory, metrics WorkerMetricsSink) *Pool {
	m := newPool(cfg, metrics)
	m.factory = factory
	return m
}
