package deck

import (
	"time"

	"kks/internal/service"
)

func (a *App) metricsFile() string {
	return service.MetricsFile(a.CacheFile, a.Client)
}

func (a *App) RestoreSamples() {
	restored := service.RestoreSamples(a.metricsFile(), time.Now())
	for _, s := range restored {
		a.PushSample(s)
	}
}

func (a *App) SaveSamples() {
	service.SaveSamples(a.metricsFile(), a.Samples)
}
