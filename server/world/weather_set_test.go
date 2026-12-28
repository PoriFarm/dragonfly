package world

import (
	"testing"
	"time"
)

// SetWeather leaves neither the cycle nor a thunderstorm behind, also one saved without its rain.
func TestSetWeather(t *testing.T) {
	w := Config{}.New()
	defer w.Close()
	w.StartWeatherCycle()
	w.StartThundering(time.Hour)
	w.SetWeather(true)
	if !w.Raining() || w.thundering() {
		t.Errorf("rain %v, thunder %v; want rain alone", w.Raining(), w.thundering())
	}
	w.StartThundering(time.Hour)
	w.SetWeather(false)
	w.set.Lock()
	raining, thundering, cycle := w.set.Raining, w.set.Thundering, w.set.WeatherCycle
	w.set.Unlock()
	if raining || thundering || cycle {
		t.Errorf("rain %v, thunder %v, cycle %v after clearing", raining, thundering, cycle)
	}
}
