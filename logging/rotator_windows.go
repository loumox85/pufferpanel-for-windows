package logging

import (
	"io"
	"sync"
)

type Rotator struct {
	sync.RWMutex
	io.WriteCloser
	backer io.WriteCloser
}

func (r *Rotator) Write(p []byte) (n int, err error) {
	r.RLock()
	defer r.RUnlock()
	if r.backer == nil {
		return len(p), nil
	}
	return r.backer.Write(p)
}

func (r *Rotator) Close() error {
	r.Lock()
	defer r.Unlock()
	if r.backer == nil {
		return nil
	}
	return r.backer.Close()
}

// StartRotation does nothing on Windows, there is no logrotate signal to wait for
func (r *Rotator) StartRotation(string) {}
