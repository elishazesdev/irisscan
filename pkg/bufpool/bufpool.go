// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package bufpool pools reusable byte buffers for response parsing: buffers
// up to maxSize are recycled, oversized ones are dropped so a huge payload
// cannot pin memory in the pool.
package bufpool

import (
	"bytes"
	"io"
	"sync"
)

// Pool recycles byte buffers up to maxSize for response parsing.
type Pool struct {
	maxSize  int
	initSize int
	sp       sync.Pool
}

func New(initBufSize, maxBufSize int) *Pool {
	return &Pool{
		maxSize:  maxBufSize,
		initSize: initBufSize,
		sp: sync.Pool{
			New: func() any {
				return bytes.NewBuffer(make([]byte, 0, initBufSize))
			},
		},
	}
}

// Execute reads src fully into a pooled buffer, hands its bytes to f, and
// recycles the buffer unless it grew past the max size.
func (p *Pool) Execute(src io.Reader, f func(b []byte) error) error {
	buf := p.sp.Get().(*bytes.Buffer)

	defer func() {
		if buf.Cap() <= p.maxSize {
			buf.Reset()
			p.sp.Put(buf)
		}
	}()

	if _, err := buf.ReadFrom(src); err != nil {
		return err
	}

	return f(buf.Bytes())
}

func (p *Pool) MaxSize() int {
	return p.maxSize
}

func (p *Pool) InitSize() int {
	return p.initSize
}
