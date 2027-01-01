package domain

type DeliveryOverview struct {
	Waiting int64 `json:"waiting"`
	Sending int64 `json:"sending"`
	Failed  int64 `json:"failed"`
	Unknown int64 `json:"unknown"`
}

func (d Delivery) CanRetryMail() bool {
	return d.ChannelType == ChannelTypeEmail && (d.ExternalTargetID == nil || d.NotificationID != nil && d.TemplateCode == "semantic-external") && d.SceneCode != SceneChallengeOTP && d.ContentTier != DeliveryContentTierSecretEphemeral && d.Status == DeliveryStatusFailed && d.LastError == "SMTP_TEMPORARY"
}
