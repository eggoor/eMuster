package cli

type jobMeta struct {
	ID             string   `json:"id"`
	CreatedAt      string   `json:"created_at"`
	Kind           string   `json:"kind"`
	Repo           string   `json:"repo,omitempty"`
	ProvidersTried []string `json:"providers_tried,omitempty"`
	Status         string   `json:"status"`
	Provider       string   `json:"provider,omitempty"`
	Reason         string   `json:"reason,omitempty"`
	ExitCode       int      `json:"exit_code"`
	Duration       string   `json:"duration,omitempty"`
	DurationMS     int64    `json:"duration_ms,omitempty"`
	BriefPath      string   `json:"brief_path,omitempty"`
	// Parent is the job from inside which this one was started, and Level how
	// deep it is nested: 1 without a parent.
	Parent string `json:"parent,omitempty"`
	Level  int    `json:"level,omitempty"`
	// AllowPaid and AllowTraining are the permissions of the job, which also
	// limit the jobs started from inside it.
	AllowPaid     bool `json:"allow_paid"`
	AllowTraining bool `json:"allow_training"`
}
