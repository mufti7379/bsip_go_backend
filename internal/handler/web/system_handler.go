package web

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"bsip-backend/internal/middleware"
	"bsip-backend/internal/repository"
	"bsip-backend/internal/service"
	"bsip-backend/internal/session"
	"bsip-backend/internal/webtpl"

	"github.com/gin-gonic/gin"
)

type SystemHandler struct {
	rbacSvc *service.RBACService
	rbac    repository.RBACRepository
	users   repository.UserRepository
	sessMgr *session.Manager
}

func NewSystemHandler(
	rbacSvc *service.RBACService,
	rbac repository.RBACRepository,
	users repository.UserRepository,
	sessMgr *session.Manager,
) *SystemHandler {
	return &SystemHandler{rbacSvc: rbacSvc, rbac: rbac, users: users, sessMgr: sessMgr}
}

func (h *SystemHandler) Roles(c *gin.Context) {
	if c.Request.Method == http.MethodPost {
		sid, sess := middleware.GetWebSession(c)
		roleName := strings.TrimSpace(c.PostForm("role"))
		if roleName != "" {
			if _, err := h.rbac.CreateRole(c.Request.Context(), roleName); err != nil {
				slog.Error("create role failed", "role", roleName, "error", err)
				sess.FlashError = "Gagal menambahkan role."
				sess.FlashMessage = ""
			} else {
				sess.FlashMessage = "Role berhasil ditambahkan"
				sess.FlashError = ""
			}
			_, _ = h.sessMgr.Save(c, sid, sess)
		}
		c.Redirect(http.StatusFound, "/system/role")
		return
	}

	roles, _ := h.rbac.ListRoles(c.Request.Context())
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/role", "title": "Role Management", "roles": roles})
}

func (h *SystemHandler) EditRole(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.Atoi(c.Param("id"))
	if err := h.rbac.UpdateRole(c.Request.Context(), id, strings.TrimSpace(c.PostForm("role"))); err != nil {
		slog.Error("update role failed", "id", id, "error", err)
		sess.FlashError = "Gagal memperbarui role."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Role berhasil diupdate"
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/system/role")
}

func (h *SystemHandler) DeleteRole(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.Atoi(c.Param("id"))
	if err := h.rbac.DeleteRole(c.Request.Context(), id); err != nil {
		slog.Error("delete role failed", "id", id, "error", err)
		sess.FlashError = "Gagal menghapus role (pastikan tidak ada user yang menggunakan role ini)."
		sess.FlashMessage = ""
	} else {
		sess.FlashMessage = "Role dihapus"
		sess.FlashError = ""
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/system/role")
}

func (h *SystemHandler) RoleAccess(c *gin.Context) {
	roleID, _ := strconv.Atoi(c.Param("id"))
	role, _ := h.rbac.FindRoleByID(c.Request.Context(), roleID)
	menus, _ := h.rbac.GetFullSidebarTree(c.Request.Context())
	menuMap := make(map[int]bool)
	subMap := make(map[int]bool)
	if lister, ok := h.rbac.(repository.RoleAccessLister); ok {
		if mm, sm, err := lister.GetRoleAccessMaps(c.Request.Context(), roleID); err == nil {
			menuMap, subMap = mm, sm
		}
	}
	webtpl.Respond(c, http.StatusOK, gin.H{
		"view":            "admin/role_access",
		"title":           "Role Access",
		"role":            role,
		"menuAccess":      menus,
		"grantedMenus":    menuMap,
		"grantedSubmenus": subMap,
	})
}

func (h *SystemHandler) ChangeAccess(c *gin.Context) {
	if !strings.EqualFold(c.GetHeader("X-Requested-With"), "XMLHttpRequest") {
		c.Redirect(http.StatusFound, "/dashboard")
		return
	}
	roleID, _ := strconv.Atoi(c.PostForm("roleId"))
	menuID, _ := strconv.Atoi(c.PostForm("menuId"))
	if roleID == 0 || menuID == 0 {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "Data tidak valid atau kosong"})
		return
	}
	granted, err := h.rbac.ToggleMenuAccess(c.Request.Context(), roleID, menuID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Gagal mengubah akses menu"})
		return
	}
	msg := "Akses menu dicabut"
	if granted {
		msg = "Akses menu diberikan"
	}
	csrfTok, _ := c.Get(middleware.CSRFTokCtxKey)
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": msg, "csrf_hash": csrfTok})
}

func (h *SystemHandler) ChangeSubmenuAccess(c *gin.Context) {
	if !strings.EqualFold(c.GetHeader("X-Requested-With"), "XMLHttpRequest") {
		c.Redirect(http.StatusFound, "/dashboard")
		return
	}
	roleID, _ := strconv.Atoi(c.PostForm("roleId"))
	submenuID, _ := strconv.Atoi(c.PostForm("submenuId"))
	if roleID == 0 || submenuID == 0 {
		c.JSON(http.StatusOK, gin.H{"status": "error", "message": "Data submenu tidak valid atau kosong"})
		return
	}
	granted, err := h.rbac.ToggleSubmenuAccess(c.Request.Context(), roleID, submenuID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"status": "error", "message": "Gagal mengubah akses submenu"})
		return
	}
	msg := "Akses dicabut"
	if granted {
		msg = "Akses diberikan"
	}
	csrfTok, _ := c.Get(middleware.CSRFTokCtxKey)
	c.JSON(http.StatusOK, gin.H{"status": "success", "message": msg, "csrf_hash": csrfTok})
}

func (h *SystemHandler) MenuList(c *gin.Context) {
	menus, _ := h.rbac.ListMenus(c.Request.Context())
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/menu", "title": "Manajemen Menu", "menus": menus})
}

func (h *SystemHandler) SubMenuList(c *gin.Context) {
	subs, _ := h.rbac.ListSubMenus(c.Request.Context())
	menus, _ := h.rbac.ListMenus(c.Request.Context())
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/submenu", "title": "Manajemen Submenu", "submenu": subs, "menus": menus})
}

func (h *SystemHandler) UserList(c *gin.Context) {
	users, _ := h.users.ListAll(c.Request.Context())
	roles, _ := h.rbac.ListRoles(c.Request.Context())
	webtpl.Respond(c, http.StatusOK, gin.H{"view": "admin/user_list", "title": "Data User Sistem", "users": users, "roles": roles})
}

func (h *SystemHandler) GetUser(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	u, _ := h.users.FindByID(c.Request.Context(), id)
	c.JSON(http.StatusOK, u)
}

func (h *SystemHandler) SaveUser(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.PostForm("id"), 10, 64)
	roleID, _ := strconv.Atoi(c.PostForm("role_id"))
	isActive := 0
	if c.PostForm("is_active") != "" && c.PostForm("is_active") != "0" {
		isActive = 1
	}
	isTemp := 0
	if c.PostForm("is_temp_password") != "" && c.PostForm("is_temp_password") != "0" {
		isTemp = 1
	}
	var tempExp *time.Time
	if raw := strings.TrimSpace(c.PostForm("temp_password_expired_at")); raw != "" {
		if t, err := time.ParseInLocation("2006-01-02 15:04:05", raw, time.Local); err == nil {
			tempExp = &t
		} else if t, err := time.ParseInLocation("2006-01-02T15:04", raw, time.Local); err == nil {
			tempExp = &t
		}
	}

	msg, err := h.rbacSvc.SaveUser(c.Request.Context(), service.SaveUserInput{
		ID:                    id,
		Email:                 c.PostForm("email"),
		NamaLengkap:           c.PostForm("nama_lengkap"),
		Jabatan:               c.PostForm("jabatan"),
		RoleID:                roleID,
		IsActive:              isActive,
		IsTempPassword:        isTemp,
		TempPasswordExpiredAt: tempExp,
		Password:              c.PostForm("password"),
	})
	if err != nil {
		sess.FlashError = msg
	} else {
		sess.FlashMessage = msg
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/system/users")
}

func (h *SystemHandler) DeleteUser(c *gin.Context) {
	sid, sess := middleware.GetWebSession(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	msg, err := h.rbacSvc.DeleteUser(c.Request.Context(), id, sess.Email)
	if err != nil {
		sess.FlashError = msg
	} else {
		sess.FlashMessage = msg
	}
	_, _ = h.sessMgr.Save(c, sid, sess)
	c.Redirect(http.StatusFound, "/system/users")
}
