package usagedto

import (
	"time"

	"github.com/SgtFlame/foundation/backend/features/usage"
)

type UsageRecord struct {
	ID             uint64    `json:"id,string"`
	Time           time.Time `json:"time"`
	UserID         uint64    `json:"userId,string,omitempty"`
	Feature        string    `json:"feature"`
	Provider       string    `json:"provider"`
	Model          string    `json:"model"`
	Level          string    `json:"level,omitempty"`
	Temperature    *float32  `json:"temperature,omitempty"`
	ConversationID uint64    `json:"conversationId,string,omitempty"`
	RoundID        uint64    `json:"roundId,string,omitempty"`
	FileID         uint64    `json:"fileId,string,omitempty"`
	InputTokens    int       `json:"inputTokens"`
	CachedTokens   int       `json:"cachedTokens"`
	OutputTokens   int       `json:"outputTokens"`
	ThinkingTokens int       `json:"thinkingTokens"`
	EmbedTokens    int       `json:"embedTokens"`
	Quantity       int64     `json:"quantity,omitempty"` // how much, where it is not tokens: a message's bytes
	Estimated      bool      `json:"estimated,omitempty"`
	CostMicros     int64     `json:"costMicros"`
	Currency       string    `json:"currency,omitempty"`    // "credits" is what credits paid, 10 000 to a credit
	KeySource      string    `json:"keySource,omitempty"`   // own, credits or free: whose AI key it was made with
	PriceMicros    int64     `json:"priceMicros,omitempty"` // what credits paid
	LatencyMs      int64     `json:"latencyMs"`
	Status         uint16    `json:"status"`
	Captured       bool      `json:"captured,omitempty"` // POST /usage/capture has its text, until it expires
	Classes        string    `json:"classes,omitempty"`  // the data classes the call held, comma separated
	Fallback       string    `json:"fallback,omitempty"` // the model the policy moved the call from
	RunID          uint64    `json:"runId,string,omitempty"`
	NodeID         string    `json:"nodeId,omitempty"`
	// What the input was made of, in bytes (forge 15l)
	SystemBytes  int `json:"systemBytes,omitempty"`
	MessageBytes int `json:"messageBytes,omitempty"`
	ResultBytes  int `json:"resultBytes,omitempty"`
	ToolBytes    int `json:"toolBytes,omitempty"`
	ToolCount    int `json:"toolCount,omitempty"`
}

func UsageRecordFrom(r usage.Record) UsageRecord {
	return UsageRecord{
		ID: r.ID, Time: r.CreatedAt, UserID: r.UserID, Feature: r.Feature, Provider: r.Provider, Model: r.ModelName, Level: r.Level, Temperature: r.Temperature,
		ConversationID: r.ConversationID, RoundID: r.RoundID, FileID: r.FileID,
		InputTokens: r.InputTokens, CachedTokens: r.CachedTokens, OutputTokens: r.OutputTokens, ThinkingTokens: r.ThinkingTokens,
		EmbedTokens: r.EmbedTokens, Quantity: r.Quantity, Estimated: r.Estimated, CostMicros: r.CostMicros, Currency: r.Currency, KeySource: r.KeySource, PriceMicros: r.PriceMicros,
		LatencyMs: r.LatencyMs, Status: r.Status, Captured: r.Captured, Classes: r.Classes, Fallback: r.Fallback,
		RunID: r.RunID, NodeID: r.NodeID,
		SystemBytes: r.SystemBytes, MessageBytes: r.MessageBytes, ResultBytes: r.ResultBytes, ToolBytes: r.ToolBytes, ToolCount: r.ToolCount,
	}
}
