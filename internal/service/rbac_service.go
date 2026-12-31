package service

import (
	"context"
	"errors"
	"strings"
	"time"

	"bsip-backend/internal/domain"
	"bsip-backend/internal/repository"

	"golang.org/x/crypto/bcrypt"
)

type RBACService struct {
	rbac     repository.RBACRepository
	users    repository.UserRepository
	sessions repository.LoginSessionRepository
}

func NewRBACService(rbac repository.RBACRepository, users repository.UserRepository, sessions repository.LoginSessionRepository) *RBACService {
	return &RBACService{rbac: rbac, users: users, sessions: sessions}
}

func (s *RBACService) CheckAction(ctx context.Context, roleID int, menuURL string, action string) (bool, error) {
	if roleID == domain.RoleSuperAdmin {
		return true, nil
	}
	perms, err := s.rbac.GetActionPermissions(ctx, roleID, menuURL)
	if err != nil {
		return false, err
	}
	switch strings.ToLower(action) {
	case "c":
		return perms.CanCreate, nil
	case "r":
		return perms.CanRead, nil
	case "u":
		return perms.CanUpdate, nil
	case "d":
		return perms.CanDelete, nil
	default:
		return false, nil
	}
}

type SaveUserInput struct {
	ID                    int64
	Email                 string
	NamaLengkap           string
	Jabatan               string
	RoleID                int
	IsActive              int
	IsTempPassword        int
	TempPasswordExpiredAt *time.Time
	Password              string
}

func (s *RBACService) SaveUser(ctx context.Context, in SaveUserInput) (string, error) {
	in.Email = strings.TrimSpace(in.Email)
	in.NamaLengkap = strings.TrimSpace(in.NamaLengkap)
	in.Jabatan = strings.TrimSpace(in.Jabatan)

	if in.ID > 0 {
		if in.Password != "" && len(in.Password) < 8 {
			return "Password minimal 8 karakter.", errors.New("password too short")
		}
		old, err := s.users.FindByID(ctx, in.ID)
		if err != nil || old == nil {
			return "User tidak ditemukan.", errors.New("not found")
		}

		var pwHash string
		if in.Password != "" {
			h, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
			if err != nil {
				return "Gagal memproses password.", err
			}
			pwHash = string(h)
		}

		u := &domain.User{
			ID:                    in.ID,
			Email:                 in.Email,
			NamaLengkap:           in.NamaLengkap,
			Jabatan:               in.Jabatan,
			RoleID:                in.RoleID,
			IsActive:              in.IsActive,
			IsTempPassword:        in.IsTempPassword,
			TempPasswordExpiredAt: in.TempPasswordExpiredAt,
			Password:              pwHash,
		}
		if err := s.users.Update(ctx, u); err != nil {
			return "Gagal memperbarui data user.", err
		}

		// Force-logout all devices when deactivated or email/role/password changed.
		if in.IsActive == 0 || pwHash != "" || old.Email != in.Email || old.RoleID != in.RoleID {
			_ = s.sessions.DeleteAllForUser(ctx, in.ID)
		}
		return "Data user berhasil diperbarui.", nil
	}

	if len(in.Password) < 8 {
		return "Password wajib diisi minimal 8 karakter untuk user baru.", errors.New("password too short")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return "Gagal memproses password.", err
	}
	u := &domain.User{
		Email:                 in.Email,
		Password:              string(h),
		NamaLengkap:           in.NamaLengkap,
		Jabatan:               in.Jabatan,
		RoleID:                in.RoleID,
		IsActive:              in.IsActive,
		IsTempPassword:        in.IsTempPassword,
		TempPasswordExpiredAt: in.TempPasswordExpiredAt,
	}
	if _, err := s.users.Create(ctx, u); err != nil {
		return "Gagal menambahkan user baru.", err
	}
	return "User baru berhasil ditambahkan.", nil
}

func (s *RBACService) DeleteUser(ctx context.Context, targetID int64, currentUserEmail string) (string, error) {
	self, _ := s.users.FindByEmail(ctx, currentUserEmail)
	if self != nil && self.ID == targetID {
		return "Tidak dapat menghapus akun yang sedang digunakan.", errors.New("cannot delete self")
	}
	if err := s.users.Delete(ctx, targetID); err != nil {
		return "Gagal menghapus user.", err
	}
	_ = s.sessions.DeleteAllForUser(ctx, targetID)
	return "User berhasil dihapus.", nil
}
