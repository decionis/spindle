package workspace

import "time"

const (
	reconnectBase = 3 * time.Second
	reconnectMax  = time.Minute
)

// reconnectDelay returns how long to wait after the given number of
// consecutive failed IRC connection attempts. It doubles from reconnectBase
// up to reconnectMax, then applies +/-20% jitter so many gateways do not retry
// in step. jitter must return a value in [0, 1).
func reconnectDelay(failures int, jitter func() float64) time.Duration {
	if failures < 1 {
		return 0
	}
	d := reconnectBase
	for i := 1; i < failures && d < reconnectMax; i++ {
		d *= 2
	}
	if d > reconnectMax {
		d = reconnectMax
	}
	factor := 0.8 + 0.4*jitter()
	return time.Duration(float64(d) * factor)
}
