package biz

import "github.com/langgenius/dify-enterprise/pkg/appdeploy"

// Sizing for one app-runner: its worker pool, the memory those workers need, and
// whether a deployment's CPU share still fits its environment's pool.
//
// CPU is pooled and memory is not, because exceeding a CPU limit throttles while
// exceeding a memory limit is an OOM kill. A pool can be an allocation budget; a
// memory ceiling has to be the runner's own.

// Slim-mode workers are IO-bound. Load tests showed a pool of four queues at
// concurrency eight while CPU remains mostly idle; two CPUs map to 16 workers.
const appRunnerWorkerPoolFactor = 8

const minAppRunnerWorkerPoolSize = 4

// A runner's memory is the base image plus its worker processes: the base holds
// the Go server and the graphon parent that preloads the Python dependencies,
// and each worker adds its own copy-on-write increment on top.
//
// The request coefficients size the processes at rest — what has to exist for
// the runner to start at all. The limit coefficients add the room those
// processes need to do work: parse a DSL, run nodes, buffer a streamed
// response. An operator may move the ceiling between the two, never below.
const (
	appRunnerMemoryBaseRequestMiB      = 384
	appRunnerMemoryPerWorkerRequestMiB = 16
	appRunnerMemoryBaseLimitMiB        = 512
	appRunnerMemoryPerWorkerLimitMiB   = 32
)

func deriveWorkerPoolSize(cpu appdeploy.MilliCPU) int {
	const milliCPUPerWorker = appdeploy.MilliCPUPerCore / appRunnerWorkerPoolFactor
	derived := int(cpu / milliCPUPerWorker)
	if cpu%milliCPUPerWorker >= (milliCPUPerWorker+1)/2 {
		derived++
	}
	if derived < minAppRunnerWorkerPoolSize {
		return minAppRunnerWorkerPoolSize
	}
	return derived
}

// ResolveWorkerPoolSize is shared by config rendering and memory sizing, which
// must agree: the YAML tells graphon how many workers to start, and the memory
// figures below are what those workers need.
func ResolveWorkerPoolSize(cpu appdeploy.MilliCPU, override int) int {
	if override > 0 {
		return override
	}
	return deriveWorkerPoolSize(cpu)
}

// ResolveRunnerMemory turns an operator's choice into the pair the container is
// given. Kubernetes rejects a limit below its request, so the two are held in
// order here rather than at every call site: a ceiling stored before a CPU raise
// can now sit under the floor that CPU implies.
func ResolveRunnerMemory(cpu appdeploy.MilliCPU, maxMiB *int64, workerPoolOverride int) (requestMiB, limitMiB int64) {
	pool := int64(ResolveWorkerPoolSize(cpu, workerPoolOverride))
	request := int64(appRunnerMemoryBaseRequestMiB + pool*appRunnerMemoryPerWorkerRequestMiB)
	limit := int64(appRunnerMemoryBaseLimitMiB + pool*appRunnerMemoryPerWorkerLimitMiB)
	if maxMiB != nil {
		limit = *maxMiB
	}
	return request, max(limit, request)
}

// MinMemoryMiB is the floor of the range an operator chooses from. It ignores
// the worker-pool override deliberately: that lives with the Kubernetes runtime
// and can move the size a runner actually gets, but not the range on offer.
func MinMemoryMiB(cpu appdeploy.MilliCPU) int64 {
	request, _ := ResolveRunnerMemory(cpu, nil, 0)
	return request
}

// RunnerMemory is what a dashboard shows for one runner's memory: what an
// operator chose, what the runner gets either way, and the floor a choice may
// not cross. Building it here keeps the worker-pool override — a Kubernetes
// knob — out of every read path.
type RunnerMemory struct {
	Max          *int64
	EffectiveMax int64
	Min          int64
}

func DashboardRunnerMemory(cpu appdeploy.MilliCPU, maxMiB *int64) RunnerMemory {
	floor, effective := ResolveRunnerMemory(cpu, maxMiB, 0)
	return RunnerMemory{Max: maxMiB, EffectiveMax: effective, Min: floor}
}

// ValidMaxMemoryMiB reports whether an operator's chosen ceiling is one this
// runner can start with; below the floor it would only buy an OOM kill. A nil
// choice is valid and means the derived default.
func ValidMaxMemoryMiB(cpu appdeploy.MilliCPU, maxMiB *int64) bool {
	return maxMiB == nil || *maxMiB >= MinMemoryMiB(cpu)
}

// ShareFits reports whether a claim of want fits a pool that already has
// occupied held against it. Every bound on CPU asks through here -- a
// deployment against its environment's pool, an environment against the
// licence -- so the comparison and its boundary condition have one spelling.
func ShareFits(pool, occupied, want appdeploy.MilliCPU) bool {
	if pool < 0 || occupied < 0 || want < 0 || occupied > pool {
		return false
	}
	return want <= pool-occupied
}
