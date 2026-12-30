package controllers

// LADO fork: DTOs of a project's LADO feature status (issue #278). They hold
// counts only, never a conversation or a draft's text.

import "time"

// LadoFeaturesResponse is every LADO feature of a project.
type LadoFeaturesResponse struct {
	ProjectID string                `json:"projectId"`
	LadoMode  bool                  `json:"ladoMode" description:"Whether the project is in LADO mode; without it the feature list is empty."`
	Features  []LadoFeatureResponse `json:"features"`
	ReadAt    time.Time             `json:"readAt"`
}

// LadoFeatureResponse is one LADO feature of a project.
type LadoFeatureResponse struct {
	ID       string `json:"id" description:"The feature: rule_proposals, skill_proposals, skill_upkeep, knowledge_garden, self_watch, log_watch, db_changes, upstream_sync, completion_check, part_review, automations, asks, browser or orchestrator_auto_clear."`
	Purpose  string `json:"purpose" description:"What the feature does, in one line."`
	State    string `json:"state" enum:"on,off,unknown" description:"unknown when LADO could not read the feature; error says what."`
	Scope    string `json:"scope" enum:"project,global" description:"global when one setting covers every project."`
	Mode     string `json:"mode,omitempty" enum:"observe,enforce" description:"The mode of a feature that has modes and is on."`
	Waiting  int    `json:"waiting" description:"The feature's results waiting for the developer."`
	Material int    `json:"material" description:"The material piled up while the feature is off."`
	Settings string `json:"settings" description:"Where the app changes the feature."`
	Error    string `json:"error,omitempty" description:"What LADO could not read, in short, when state is unknown."`
}
