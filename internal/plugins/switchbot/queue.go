package switchbot

import (
	"context"
	"net/http"
	"time"
)

const minSceneSendInterval = 5 * time.Second

type sceneExecution struct {
	ctx     context.Context
	sceneID string
	result  chan sceneResult
}

type sceneResult struct {
	value map[string]any
	err   error
}

// enqueueScene は画面・ツールからの操作を同じ FIFO に入れ、実行結果を待つ。
func (c *Client) enqueueScene(ctx context.Context, sceneID string) (map[string]any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	job := sceneExecution{ctx: ctx, sceneID: sceneID, result: make(chan sceneResult, 1)}
	c.sceneMu.Lock()
	c.sceneQueue = append(c.sceneQueue, job)
	if !c.sceneRunning {
		c.sceneRunning = true
		go c.runScenes()
	}
	c.sceneMu.Unlock()
	select {
	case result := <-job.result:
		return result.value, result.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// runScenes はキューを順に処理し、空になったら終了する。
func (c *Client) runScenes() {
	for {
		c.sceneMu.Lock()
		if len(c.sceneQueue) == 0 {
			c.sceneRunning = false
			c.sceneMu.Unlock()
			return
		}
		job := c.sceneQueue[0]
		c.sceneQueue[0] = sceneExecution{}
		c.sceneQueue = c.sceneQueue[1:]
		c.sceneMu.Unlock()
		value, err := c.executeScene(job.ctx, job.sceneID)
		job.result <- sceneResult{value: value, err: err}
	}
}

// sendScene は認証の再試行も含め、送信開始の間隔を最低5秒空ける。
// runScenes だけが呼ぶため、実行中の操作と次の操作が重ならない。
func (c *Client) sendScene(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	if wait := time.Until(c.nextSceneSend); wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-timer.C:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// キューで待ったあとの時刻で署名する。
	if err := c.applyAuth(req); err != nil {
		return nil, err
	}
	c.nextSceneSend = time.Now().Add(minSceneSendInterval)
	return c.http.Do(req)
}
