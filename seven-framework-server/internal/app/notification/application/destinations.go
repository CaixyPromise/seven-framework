package application

import (
	"context"
	"errors"
	"strings"

	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/notification/domain"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/notification/facade"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
)

// ValidateDestinations runs the same scoped checks as publication, without
// creating a notification or contacting any provider.
func (s *Service) ValidateDestinations(ctx context.Context, r facade.PublishRequest, expected string) error {
	if len(r.Audience.UserIDs)+len(r.Audience.RoleIDs) > 0 {
		if _, err := domain.NormalizeOptionalAudience(r.Audience.UserIDs, r.Audience.RoleIDs); err != nil {
			return apperrors.Params("站内信接收人无效")
		}
	}
	external, _, err := s.prepareExternalRecipients(ctx, r.ExternalRecipients)
	if err != nil {
		return err
	}
	static, err := s.prepareStaticRoutes(ctx, r.StaticRoutes)
	if err != nil {
		return err
	}
	for _, x := range external {
		if x.channel.ChannelType != expected {
			return apperrors.Params("应用连接类型不匹配")
		}
	}
	for _, x := range static {
		if x.channel.ChannelType != expected {
			return apperrors.Params("群机器人类型不匹配")
		}
	}
	return nil
}

// Resolve exactly one encrypted target after claiming the delivery. Never
// persist the decrypted address in an Outbox message or delivery row.
func (s *Service) hydrateMailRecipient(ctx context.Context, d *domain.Delivery, c *domain.Channel) error {
	invalid := errors.New("mail target unavailable")
	if c == nil || s.secrets == nil || c.Status != domain.ChannelStatusEnabled || c.ChannelType != domain.ChannelTypeEmail || c.ScopeID != s.scopeID || d.NotificationID == nil || d.ExternalTargetID == nil || d.TemplateCode != "semantic-external" {
		return invalid
	}
	t, err := s.repo.FindExternalTargetByID(ctx, *d.ExternalTargetID)
	if err != nil || t == nil || t.ScopeID != s.scopeID || t.NotificationID != *d.NotificationID || t.ConnectionRef != c.ChannelCode || t.ProviderCode != c.ChannelType || t.IdentityKind != domain.ExternalIdentityEmail {
		return invalid
	}
	value, err := s.secrets.DecryptString(ctx, targetSecretValue(t))
	if err != nil {
		return invalid
	}
	normalized, err := domain.NormalizeExternalTargetSubject(t.IdentityKind, value)
	if err != nil || strings.ContainsAny(d.RenderedSubject, "\r\n") {
		return invalid
	}
	d.Target = normalized
	return nil
}
