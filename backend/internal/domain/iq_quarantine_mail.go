package domain

import "time"

// IQQuarantineMail stores only the information needed to render a notification.
type IQQuarantineMail struct {
	Scope                                              string // "group" or "account". Legacy payloads without a scope are account-wide.
	CycleID, AccountID, GroupID, SourceRunID           int64
	Event, AccountName, GroupName, ModelID, PromptName string
	Score, PassScore                                   float64
	BaselineScore                                      *float64
	StartedAt                                          time.Time
	NextRunAt                                          *time.Time
	RecoveryPasses                                     int
	ReleasedAt                                         *time.Time
	Manual                                             bool
	Scores                                             []float64
	Emails                                             []string `json:"-"`
}

type IQQuarantineDelivery struct {
	ID        int64
	Recipient string
	Attempts  int
	Mail      IQQuarantineMail
}
