package application

import (
	"context"
	"errors"
	"fmt"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/external_login/domain"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/external_login/facade"
	platformfacade "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/app/platform/facade"
	apperrors "github.com/CaixyPromise/seven-framework/seven-framework-server/internal/common/errors"
	"github.com/CaixyPromise/seven-framework/seven-framework-server/internal/shared/stepup"
	"strings"
)

var errGrantUnavailable = errors.New("external grant missing, revoked or expired")
var errCheckUnavailable = apperrors.Operation("暂时无法检查授权，请稍后重试")

func UnlinkBinding(user, id int64) string {
	return fmt.Sprintf("external-login:me:%d|unlink:%d", user, id)
}

func (s *Service) currentIdentity(ctx context.Context, user, id int64, lock bool) (*domain.ExternalIdentity, error) {
	if user <= 0 || id <= 0 {
		return nil, apperrors.Params("请选择已绑定的账号")
	}
	item, err := s.repo.OwnedIdentity(ctx, user, id, lock)
	if err != nil {
		return nil, err
	}
	if item == nil || item.UserID != user || item.Status != domain.IdentityStatusActive {
		return nil, apperrors.NotFound("找不到已绑定的账号")
	}
	if item.ProviderCode != "github" && item.ProviderCode != "google" {
		return nil, apperrors.Forbidden("此登录方式由管理员管理")
	}
	return item, nil
}

func (s *Service) CheckCurrentGrant(ctx context.Context, user, id int64) (bool, error) {
	item, err := s.currentIdentity(ctx, user, id, false)
	if err != nil {
		return false, err
	}
	_, err = s.AcquireAccessToken(ctx, facade.AcquireAccessTokenRequest{IdentityID: id, UserID: user, ProviderCode: item.ProviderCode, TokenPurpose: domain.TokenPurposeLogin})
	if errors.Is(err, errGrantUnavailable) {
		return false, nil
	}
	if err != nil {
		return false, errCheckUnavailable
	}
	return true, nil
}

func (s *Service) UnlinkCurrentIdentity(ctx context.Context, user, id int64, source facade.TrustedSource, proof stepup.ProofMetadata) error {
	if err := stepup.Require(proof, StepUpActionExternalLoginIdentityStatusChange, UnlinkBinding(user, id)); err != nil {
		return err
	}
	if s.credentials == nil || s.platform == nil || s.sessions == nil || s.transactor == nil || !s.transactor.Enabled() {
		return apperrors.Operation("暂时无法解绑")
	}
	return s.withTransaction(ctx, func(tx context.Context) error {
		_, err := s.currentIdentity(tx, user, id, true)
		if err != nil {
			return err
		}
		platform, err := s.platform.ResolvePlatformCode(tx, platformfacade.ResolvePlatformRequest{TrustedSource: platformfacade.TrustedSource{Host: source.Host, Origin: source.Origin, Referer: source.Referer}})
		if err != nil {
			return err
		}
		pw, err := s.credentials.FindActivePasswordByUserID(tx, user)
		if err != nil {
			return err
		}
		available := pw != nil && strings.TrimSpace(pw.PasswordHash) != "" && s.platform.RequireLoginMethod(tx, platform, "PASSWORD", "") == nil
		if !available {
			keys, err := s.credentials.ListActivePasskeys(tx, user)
			if err != nil {
				return err
			}
			available = len(keys) > 0 && s.platform.RequireLoginMethod(tx, platform, "PASSKEY", "") == nil
		}
		if !available {
			return apperrors.ObjectState("请先设置可用的密码或通行密钥，再解除绑定")
		}
		return s.changeIdentityStatus(tx, user, id, domain.IdentityStatusUnlinked, "用户解除绑定")
	})
}
