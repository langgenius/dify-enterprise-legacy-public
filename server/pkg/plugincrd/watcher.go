package plugincrd

import (
	"container/heap"
	"context"
	"sync"
	"time"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
	"github.com/langgenius/dify-enterprise/pkg/kube/informers"
	kerr "k8s.io/apimachinery/pkg/api/errors"
)

var (
	_ heap.Interface = &priorityQueue{}
)

// period between observations of same object
const checkPeriod = time.Second * 10

// checkPeriod returns the observation's re-check interval, falling back to the
// package default when unset.
func (o *Observation) checkPeriod() time.Duration {
	if o.CheckPeriod > 0 {
		return o.CheckPeriod
	}
	return checkPeriod
}

// time to sleep when working queue is empty
const idlePeriod = time.Second

type Observation struct {
	ExpireAt  time.Time
	Namespace string
	Name      string

	// CheckPeriod overrides the default interval between re-observations of this
	// object. When zero, the package default checkPeriod is used. A shorter
	// period (e.g. for scale-from-zero activation) detects readiness sooner at
	// the cost of more frequent informer-cache reads.
	CheckPeriod time.Duration

	OnBuilding       func(plugin *plugincrdv1.DifyPlugin)
	OnBuildComplete  func(plugin *plugincrdv1.DifyPlugin)
	OnBuildFail      func(plugin *plugincrdv1.DifyPlugin)
	OnRunning        func(plugin *plugincrdv1.DifyPlugin)
	OnRunningSuccess func(plugin *plugincrdv1.DifyPlugin)

	// OnTimeout is invoked after ExpireAt
	OnTimeout func()
	// OnError is for errors produced by program itself
	OnError func(err error)

	// Terminated observer no longer receives signals
	Terminated func() bool

	nextCheck time.Time
}

type priorityQueue struct {
	data []*Observation
}

func (p *priorityQueue) Len() int {
	return len(p.data)
}

func (p *priorityQueue) Less(i, j int) bool {
	return p.data[i].nextCheck.Before(p.data[j].nextCheck)
}

func (p *priorityQueue) Swap(i, j int) {
	p.data[i], p.data[j] = p.data[j], p.data[i]
}

func (p *priorityQueue) Push(x any) {
	p.data = append(p.data, x.(*Observation))
}

func (p *priorityQueue) Pop() any {
	ret := p.data[len(p.data)-1]
	p.data = p.data[:len(p.data)-1]
	return ret
}

type PluginWatcher struct {
	informer informers.GenericInformer[*plugincrdv1.DifyPlugin]
	q        heap.Interface
	stopped  bool
	mu       sync.Mutex
}

func NewPluginWatcher(informer informers.GenericInformer[*plugincrdv1.DifyPlugin]) *PluginWatcher {
	return &PluginWatcher{
		informer: informer,
		q:        &priorityQueue{},
		stopped:  false,
	}
}

func (p *PluginWatcher) pop() *Observation {
	p.mu.Lock()
	defer p.mu.Unlock()
	return heap.Pop(p.q).(*Observation)
}

func (p *PluginWatcher) push(obs *Observation) {
	p.mu.Lock()
	defer p.mu.Unlock()
	heap.Push(p.q, obs)
}

func (p *PluginWatcher) hasObservation() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.q.Len() > 0
}

func (p *PluginWatcher) Start(ctx context.Context, stopped chan struct{}) {
	ticker := time.NewTicker(idlePeriod)
	defer ticker.Stop()
	for {
		if p.informer.IsStopped() || p.stopped {
			close(stopped)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for p.hasObservation() {
				obs := p.pop()
				if obs.Terminated() {
					continue
				}
				if obs.nextCheck.After(time.Now()) {
					time.Sleep(time.Until(obs.nextCheck))
				}
				p.handleOne(obs)
				if !obs.Terminated() {
					obs.nextCheck = time.Now().Add(obs.checkPeriod())
					p.push(obs)
				}
			}
		}
	}
}

func (p *PluginWatcher) tryGet(namespace, name string) (*plugincrdv1.DifyPlugin, error) {
	dpn, err := p.informer.Get(namespace, name)
	if err != nil {
		if kerr.IsNotFound(err) {
			fromClient, err := p.informer.GetFromClient(context.TODO(), namespace, name)
			if err != nil {
				return nil, err
			}
			return fromClient, nil
		}
		return nil, err
	}
	return dpn, nil
}

func (p *PluginWatcher) handleOne(obs *Observation) {
	dpn, err := p.tryGet(obs.Namespace, obs.Name)
	if err != nil {
		obs.OnError(err)
		return
	}
	if time.Now().After(obs.ExpireAt) {
		obs.OnTimeout()
		return
	}
	if dpn.Status.State == plugincrdv1.PluginStateRunning && obs.OnRunningSuccess != nil {
		obs.OnRunningSuccess(dpn)
	}
	if dpn.Status.State == plugincrdv1.PluginStateBuildCompleted && obs.OnBuildComplete != nil {
		obs.OnBuildComplete(dpn)
	}
	if dpn.Status.State == plugincrdv1.PluginStateBuilding && obs.OnBuilding != nil {
		obs.OnBuilding(dpn)
	}
	if dpn.Status.State == plugincrdv1.PluginStateUnhealthy && obs.OnRunning != nil {
		obs.OnRunning(dpn)
	}
	if dpn.Status.State == plugincrdv1.PluginStateBuildFailed && obs.OnBuildFail != nil {
		obs.OnBuildFail(dpn)
	}
}

func (p *PluginWatcher) Stop() {
	p.stopped = true
}

func (p *PluginWatcher) Watch(observation *Observation) {
	// just in case the resource is deleted before watching
	_, err := p.informer.GetFromClient(context.TODO(), observation.Namespace, observation.Name)
	if err != nil {
		observation.OnError(err)
		return
	}
	p.push(observation)
}
