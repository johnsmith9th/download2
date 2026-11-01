//go:build race

package main

// 这一条只在 -race 下编译，因为它钉的是「循环外那一次刷药丸必须投到循环上跑」这条
// 口径本身 —— 不投的话，两条 goroutine 同碰 entries 那张 map 可以连续跑几万次都不出事，
// 也可以下一次直接 throw「concurrent map read and map write」把进程带走（真机丢过一次，
// 而且是 windowsgui：没有 stderr、没有事件日志、没有 WER）。只有 -race 能稳定说出这一句。
//
// 跑法：go test -race -run TestPostStatusGoesThroughTheLoop
// 把 postStatus 里的 settle 改回直接 pushStatus，这一条会在几毫秒内被 -race 判死。

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"download2/internal/detect"
)

func TestPostStatusGoesThroughTheLoop(t *testing.T) {
	src := t.TempDir()
	hub, err := newHub(t.TempDir(), quietLog(), readySettings(src, t.TempDir()))
	if err != nil {
		t.Fatalf("newHub: %v", err)
	}
	// 非得真起来不可：还没监听时 settle 走的是「就地执行」那一支，
	// 那正是设计允许的（循环 goroutine 不存在），也就测不到并发。
	if err := hub.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer hub.Shutdown()
	if !hub.isRunning() {
		t.Fatal("监听没起来，这一条测不到循环 goroutine")
	}

	var wg sync.WaitGroup
	stop := time.Now().Add(2 * time.Second)
	wg.Add(2)
	// 循环那一边写：事件经 Post 排队，最终在那条循环 goroutine 上 mapassign。
	go func() {
		defer wg.Done()
		for i := 0; time.Now().Before(stop); i++ {
			p := filepath.Join(src, fmt.Sprintf("f%d.crdownload", i))
			hub.settle(func() { hub.OnEvent(detect.Event{Kind: detect.EvCreate, Path: p}) })
		}
	}()
	// 搬运那一边读：每「搬完」一次就刷一遍药丸，和 worker 的收尾一模一样。
	go func() {
		defer wg.Done()
		for time.Now().Before(stop) {
			hub.postStatus("")
		}
	}()
	wg.Wait()
}
