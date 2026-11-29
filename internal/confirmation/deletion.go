// Package confirmation issues short-lived, single-use delete confirmations.
package confirmation

import (
	"crypto/rand"
	"sync"
	"time"
)

const lifetime = 2 * time.Minute

type Deletions struct {
	pending sync.Map
}

func (d *Deletions) Begin(target string) string {
	token := rand.Text()
	d.pending.Store(token, target)
	time.AfterFunc(lifetime, func() { d.pending.Delete(token) })
	return token
}

func (d *Deletions) Consume(token, target string) bool {
	return token != "" && d.pending.CompareAndDelete(token, target)
}
