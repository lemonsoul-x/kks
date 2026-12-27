package deck

import (
	"time"

	"kks/internal/service"
)

func (a *app) metricsFile() string {
	return service.MetricsFile(a.cacheFile, a.client)
}

func (a *app) restoreSamples() {
	restored := service.RestoreSamples(a.metricsFile(), time.Now())
	for _, s := range restored {
		a.pushSample(s)
	}
}

func (a *app) saveSamples() {
	service.SaveSamples(a.metricsFile(), a.samples)
}
