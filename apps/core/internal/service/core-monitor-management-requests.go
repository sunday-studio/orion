package service

type CoreManagedMonitorCreateRequest struct {
	Name                      string                 `json:"name" binding:"required"`
	Description               *string                `json:"description"`
	Type                      string                 `json:"type,omitempty"`
	Kind                      string                 `json:"kind" binding:"required"`
	Config                    map[string]interface{} `json:"config" binding:"required"`
	SecretRefs                map[string]interface{} `json:"secret_refs,omitempty"`
	IntervalSeconds           int                    `json:"interval_seconds,omitempty"`
	TimeoutSeconds            int                    `json:"timeout_seconds,omitempty"`
	ConfirmationPeriodSeconds int                    `json:"confirmation_period_seconds,omitempty"`
	ConfirmationCheckCount    int                    `json:"confirmation_check_count,omitempty"`
	RecoveryPeriodSeconds     int                    `json:"recovery_period_seconds,omitempty"`
	// AutoIncident opens an incident when the monitor fails (default true). AutoAlert sends an alert for it
	// (default true) and needs AutoIncident.
	AutoIncident *bool `json:"auto_incident,omitempty"`
	AutoAlert    *bool `json:"auto_alert,omitempty"`
	Paused       bool  `json:"paused,omitempty"`
	// RunbookURL (http or https) is shown on incidents for this monitor.
	RunbookURL string `json:"runbook_url,omitempty"`
}

type CoreManagedMonitorUpdateRequest struct {
	Name                      *string                `json:"name,omitempty"`
	Description               *string                `json:"description,omitempty"`
	Type                      *string                `json:"type,omitempty"`
	Kind                      *string                `json:"kind,omitempty"`
	Config                    map[string]interface{} `json:"config,omitempty"`
	SecretRefs                map[string]interface{} `json:"secret_refs,omitempty"`
	IntervalSeconds           *int                   `json:"interval_seconds,omitempty"`
	TimeoutSeconds            *int                   `json:"timeout_seconds,omitempty"`
	ConfirmationPeriodSeconds *int                   `json:"confirmation_period_seconds,omitempty"`
	ConfirmationCheckCount    *int                   `json:"confirmation_check_count,omitempty"`
	RecoveryPeriodSeconds     *int                   `json:"recovery_period_seconds,omitempty"`
	// AutoIncident and AutoAlert change the incident and alert switches. Turning the incident off turns
	// the alert off too unless the request says otherwise; an alert without an incident is rejected.
	AutoIncident *bool `json:"auto_incident,omitempty"`
	AutoAlert    *bool `json:"auto_alert,omitempty"`
	Paused       *bool `json:"paused,omitempty"`
	// RunbookURL sets the runbook link; an empty string clears it.
	RunbookURL *string `json:"runbook_url,omitempty"`
}
