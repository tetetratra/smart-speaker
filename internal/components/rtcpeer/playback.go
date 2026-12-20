package rtcpeer

import (
	"sync"

	"github.com/pion/interceptor"
	"github.com/pion/rtp"
)

// outboundRTP は既存のPion送信経路を通った音声のRTP上の位置だけを覚える。
// ブラウザーは同じ位置を使って、送り終えた音声と再生した音声を区別する。
type outboundRTP struct {
	interceptor.NoOp
	mu              sync.Mutex
	ssrc, timestamp uint32
	ok              bool
}

func (o *outboundRTP) NewInterceptor(string) (interceptor.Interceptor, error) { return o, nil }

func (o *outboundRTP) BindLocalStream(_ *interceptor.StreamInfo, writer interceptor.RTPWriter) interceptor.RTPWriter {
	return interceptor.RTPWriterFunc(func(h *rtp.Header, payload []byte, attrs interceptor.Attributes) (int, error) {
		n, err := writer.Write(h, payload, attrs)
		if err == nil && n > 0 && h != nil {
			o.mu.Lock()
			o.ssrc, o.timestamp, o.ok = h.SSRC, h.Timestamp, true
			o.mu.Unlock()
		}
		return n, err
	})
}

func (o *outboundRTP) point() (uint32, uint32, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.ssrc, o.timestamp, o.ok
}
