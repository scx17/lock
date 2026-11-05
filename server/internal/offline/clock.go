package offline

import "time"

type SystemClock struct{ boot string }

func NewSystemClock() (*SystemClock, error) {
	boot, err := bootID()
	if err != nil {
		return nil, err
	}
	return &SystemClock{boot: boot}, nil
}
func (c *SystemClock) Now() time.Time { return time.Now() }
func (c *SystemClock) Reading() (string, int64, error) {
	ticks, err := unbiasedTime()
	return c.boot, ticks, err
}
