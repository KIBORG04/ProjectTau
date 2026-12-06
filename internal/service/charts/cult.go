package charts

import (
	"html/template"
	"ssstatistics/internal/domain"
	r "ssstatistics/internal/repository"
	"ssstatistics/internal/utils"
	"ssstatistics/pkg/chartjs"

	"gorm.io/gorm/clause"
)

func Cult() []template.JS {
	// Load data
	var cultInfo []domain.CultInfo
	r.Database.Preload(clause.Associations).Find(&cultInfo)

	aspectsPool := make([]domain.Aspects, 0, len(cultInfo))
	for _, cult := range cultInfo {
		// skip cult from portal
		if cult.AnomaliesDestroyed == 0 && cult.RunesOnStation == 0 && cult.EndFavor == 1000 {
			continue
		}
		aspectsPool = append(aspectsPool, cult.Aspects)
	}
	ritesPool := make([]domain.RitenameByCount, 0, len(cultInfo))
	for _, cult := range cultInfo {
		// skip cult from portal
		if cult.AnomaliesDestroyed == 0 && cult.RunesOnStation == 0 && cult.EndFavor == 1000 {
			continue
		}
		ritesPool = append(ritesPool, cult.RitenameByCount)
	}

	if len(ritesPool) == 0 {
		return nil
	}

	ritesFields := utils.JsonFieldNames(&ritesPool[0], nil)
	aspectsFields := utils.JsonFieldNames(&aspectsPool[0], nil)

	ritesCoords := makeAverageCoords(ritesFields, ritesPool)
	aspectsCoords := makeAverageCoords(aspectsFields, aspectsPool)

	// Create chart
	ritesChart := chartjs.New("bar").
		SetLabels(ritesFields).
		AddDataset(chartjs.BarDataset("Rites", ritesCoords))
	aspectChart := chartjs.New("bar").
		SetLabels(aspectsFields).
		AddDataset(chartjs.BarDataset("Aspects", aspectsCoords))

	return chartjs.RenderCharts(ritesChart, aspectChart)
}
