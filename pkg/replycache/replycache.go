package replycache

import (
	"container/list"
	"sync"
)

type Key struct {
	ChatID int64
	MsgID  int64
}

type entry struct {
	Key
	SenderID int64
}

type LRU struct {
	mu   sync.RWMutex
	cap  int
	ll   *list.List            // front = 最近使用
	idx  map[Key]*list.Element // Key -> node(*entry)
	size int
}

func NewLRU(cap int) *LRU {
	if cap <= 0 {
		cap = 1000
	}
	return &LRU{
		cap: cap, ll: list.New(), idx: make(map[Key]*list.Element),
	}
}

func (c *LRU) Put(chatID, msgID, senderID int64) {
	if chatID == 0 || msgID == 0 || senderID == 0 {
		return
	}
	k := Key{ChatID: chatID, MsgID: msgID}

	c.mu.Lock()
	defer c.mu.Unlock()

	if el, ok := c.idx[k]; ok {
		el.Value.(*entry).SenderID = senderID
		c.ll.MoveToFront(el)
		return
	}
	el := c.ll.PushFront(&entry{Key: k, SenderID: senderID})
	c.idx[k] = el
	c.size++

	if c.size > c.cap {
		tail := c.ll.Back()
		if tail != nil {
			ent := tail.Value.(*entry)
			delete(c.idx, ent.Key)
			c.ll.Remove(tail)
			c.size--
		}
	}
}

func (c *LRU) Get(chatID, msgID int64) (senderID int64, ok bool) {
	if chatID == 0 || msgID == 0 {
		return 0, false
	}
	k := Key{ChatID: chatID, MsgID: msgID}

	c.mu.RLock()
	el, ok := c.idx[k]
	c.mu.RUnlock()
	if !ok {
		return 0, false
	}

	// 可选：读也提升热度
	c.mu.Lock()
	c.ll.MoveToFront(el)
	senderID = el.Value.(*entry).SenderID
	c.mu.Unlock()
	return senderID, true
}
