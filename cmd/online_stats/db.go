package main

import "ssstatistics/internal/errodb"

func FetchNewRoundsFromDB(cfg *OnlineStatsConfig, lastID int) ([]Round, error) {
	rows, err := errodb.FetchNewOnlineRounds(&cfg.RemoteDB, lastID)
	if err != nil {
		return nil, err
	}
	out := make([]Round, 0, len(rows))
	for _, r := range rows {
		out = append(out, Round{
			ID:            r.ID,
			StartDatetime: r.StartDatetime,
			EndDatetime:   r.EndDatetime,
			ServerPort:    r.ServerPort,
			Players:       r.Players,
		})
	}
	return out, nil
}
