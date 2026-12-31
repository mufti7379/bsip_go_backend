package repository

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"bsip-backend/internal/domain"
)

type RBACRepository interface {
	ListRoles(ctx context.Context) ([]domain.Role, error)
	FindRoleByID(ctx context.Context, id int) (*domain.Role, error)
	CreateRole(ctx context.Context, name string) (int, error)
	UpdateRole(ctx context.Context, id int, name string) error
	DeleteRole(ctx context.Context, id int) error

	ListMenus(ctx context.Context) ([]domain.Menu, error)
	ListSubMenus(ctx context.Context) ([]domain.SubMenu, error)
	GetSidebarTree(ctx context.Context, roleID int) ([]domain.SidebarGroup, error)
	GetFullSidebarTree(ctx context.Context) ([]domain.Menu, error)

	ToggleMenuAccess(ctx context.Context, roleID, menuID int) (granted bool, err error)
	ToggleSubmenuAccess(ctx context.Context, roleID, submenuID int) (granted bool, err error)

	CountSubMenus(ctx context.Context) (int, error)
	HasSubmenuAccess(ctx context.Context, roleID int, uri string) (bool, error)
	GetActionPermissions(ctx context.Context, roleID int, uri string) (domain.ActionPermissions, error)
}

// RoleAccessLister is implemented by MySQLRBACRepo to hydrate checked states on /system/role/access/:id.
type RoleAccessLister interface {
	GetRoleAccessMaps(ctx context.Context, roleID int) (map[int]bool, map[int]bool, error)
}

type MySQLRBACRepo struct {
	db *sql.DB
}

func NewMySQLRBACRepo(db *sql.DB) *MySQLRBACRepo {
	return &MySQLRBACRepo{db: db}
}

func (r *MySQLRBACRepo) ListRoles(ctx context.Context) ([]domain.Role, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, role FROM user_role ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Role
	for rows.Next() {
		var rl domain.Role
		if err := rows.Scan(&rl.ID, &rl.Role); err != nil {
			return nil, err
		}
		out = append(out, rl)
	}
	return out, rows.Err()
}

func (r *MySQLRBACRepo) FindRoleByID(ctx context.Context, id int) (*domain.Role, error) {
	var rl domain.Role
	err := r.db.QueryRowContext(ctx, `SELECT id, role FROM user_role WHERE id = ? LIMIT 1`, id).Scan(&rl.ID, &rl.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &rl, nil
}

func (r *MySQLRBACRepo) CreateRole(ctx context.Context, name string) (int, error) {
	res, err := r.db.ExecContext(ctx, `INSERT INTO user_role (role) VALUES (?)`, name)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	return int(id), err
}

func (r *MySQLRBACRepo) UpdateRole(ctx context.Context, id int, name string) error {
	_, err := r.db.ExecContext(ctx, `UPDATE user_role SET role = ? WHERE id = ?`, name, id)
	return err
}

func (r *MySQLRBACRepo) DeleteRole(ctx context.Context, id int) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM user_role WHERE id = ?`, id)
	return err
}

func (r *MySQLRBACRepo) ListMenus(ctx context.Context) ([]domain.Menu, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, menu, is_title, sort, is_active FROM user_menu ORDER BY sort ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Menu
	for rows.Next() {
		var m domain.Menu
		if err := rows.Scan(&m.ID, &m.Menu, &m.IsTitle, &m.Sort, &m.IsActive); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (r *MySQLRBACRepo) ListSubMenus(ctx context.Context) ([]domain.SubMenu, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, menu_id, parent_id, title, url, icon, is_active, sort FROM user_sub_menu ORDER BY sort ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanSubMenus(rows)
}

func (r *MySQLRBACRepo) GetSidebarTree(ctx context.Context, roleID int) ([]domain.SidebarGroup, error) {
	menuRows, err := r.db.QueryContext(ctx,
		`SELECT m.id, m.menu, m.sort
		 FROM user_menu m
		 JOIN user_access_menu a ON m.id = a.menu_id
		 WHERE a.role_id = ? AND m.is_active = 1
		 ORDER BY m.sort ASC`, roleID)
	if err != nil {
		return nil, err
	}
	var menus []domain.Menu
	for menuRows.Next() {
		var m domain.Menu
		if err := menuRows.Scan(&m.ID, &m.Menu, &m.Sort); err != nil {
			menuRows.Close()
			return nil, err
		}
		menus = append(menus, m)
	}
	menuRows.Close()

	subRows, err := r.db.QueryContext(ctx,
		`SELECT s.id, s.menu_id, s.parent_id, s.title, s.url, s.icon, s.is_active, s.sort
		 FROM user_sub_menu s
		 JOIN user_access_submenu a ON s.id = a.submenu_id
		 WHERE a.role_id = ? AND s.is_active = 1
		 ORDER BY s.sort ASC`, roleID)
	if err != nil {
		return nil, err
	}
	subs, err := scanSubMenus(subRows)
	subRows.Close()
	if err != nil {
		return nil, err
	}

	byMenu := make(map[int][]domain.SubMenu)
	for _, s := range subs {
		byMenu[s.MenuID] = append(byMenu[s.MenuID], s)
	}

	sidebar := make([]domain.SidebarGroup, 0, len(menus))
	for _, m := range menus {
		sidebar = append(sidebar, domain.SidebarGroup{
			Menu:    m.Menu,
			IsTitle: true,
			Submenu: buildSubmenuTree(byMenu[m.ID], nil),
		})
	}
	return sidebar, nil
}

func (r *MySQLRBACRepo) GetFullSidebarTree(ctx context.Context) ([]domain.Menu, error) {
	menus, err := r.ListMenus(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, menu_id, parent_id, title, url, icon, is_active, sort
		 FROM user_sub_menu WHERE is_active = 1 ORDER BY sort ASC`)
	if err != nil {
		return nil, err
	}
	subs, err := scanSubMenus(rows)
	rows.Close()
	if err != nil {
		return nil, err
	}

	byMenu := make(map[int][]domain.SubMenu)
	for _, s := range subs {
		byMenu[s.MenuID] = append(byMenu[s.MenuID], s)
	}
	for i := range menus {
		menus[i].SubmenuTree = buildSubmenuTree(byMenu[menus[i].ID], nil)
	}
	return menus, nil
}

func (r *MySQLRBACRepo) GetRoleAccessMaps(ctx context.Context, roleID int) (map[int]bool, map[int]bool, error) {
	menuMap := make(map[int]bool)
	subMap := make(map[int]bool)

	mRows, err := r.db.QueryContext(ctx, `SELECT menu_id FROM user_access_menu WHERE role_id = ?`, roleID)
	if err != nil {
		return nil, nil, err
	}
	for mRows.Next() {
		var mid int
		if err := mRows.Scan(&mid); err == nil {
			menuMap[mid] = true
		}
	}
	mRows.Close()

	sRows, err := r.db.QueryContext(ctx, `SELECT submenu_id FROM user_access_submenu WHERE role_id = ?`, roleID)
	if err != nil {
		return nil, nil, err
	}
	for sRows.Next() {
		var sid int
		if err := sRows.Scan(&sid); err == nil {
			subMap[sid] = true
		}
	}
	sRows.Close()

	return menuMap, subMap, nil
}

func (r *MySQLRBACRepo) ToggleMenuAccess(ctx context.Context, roleID, menuID int) (bool, error) {
	var id int64
	err := r.db.QueryRowContext(ctx,
		`SELECT id FROM user_access_menu WHERE role_id = ? AND menu_id = ? LIMIT 1`, roleID, menuID).Scan(&id)
	if err == nil {
		_, err = r.db.ExecContext(ctx, `DELETE FROM user_access_menu WHERE id = ?`, id)
		return false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	_, err = r.db.ExecContext(ctx, `INSERT INTO user_access_menu (role_id, menu_id) VALUES (?, ?)`, roleID, menuID)
	return true, err
}

func (r *MySQLRBACRepo) ToggleSubmenuAccess(ctx context.Context, roleID, submenuID int) (bool, error) {
	var id int64
	err := r.db.QueryRowContext(ctx,
		`SELECT id FROM user_access_submenu WHERE role_id = ? AND submenu_id = ? LIMIT 1`, roleID, submenuID).Scan(&id)
	if err == nil {
		_, err = r.db.ExecContext(ctx, `DELETE FROM user_access_submenu WHERE id = ?`, id)
		return false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	_, err = r.db.ExecContext(ctx,
		`INSERT INTO user_access_submenu (role_id, submenu_id, c, r, u, d) VALUES (?, ?, 1, 1, 1, 1)`, roleID, submenuID)
	return true, err
}

func (r *MySQLRBACRepo) CountSubMenus(ctx context.Context) (int, error) {
	var cnt int
	err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_sub_menu`).Scan(&cnt)
	return cnt, err
}

func (r *MySQLRBACRepo) HasSubmenuAccess(ctx context.Context, roleID int, uri string) (bool, error) {
	trimmed := strings.Trim(uri, "/")
	withSlash := "/" + trimmed
	var cnt int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*)
		 FROM user_sub_menu usm
		 JOIN user_access_submenu uas ON usm.id = uas.submenu_id
		 WHERE uas.role_id = ? AND (usm.url = ? OR usm.url = ?)`,
		roleID, withSlash, trimmed).Scan(&cnt)
	return cnt > 0, err
}

func (r *MySQLRBACRepo) GetActionPermissions(ctx context.Context, roleID int, uri string) (domain.ActionPermissions, error) {
	if roleID == domain.RoleSuperAdmin {
		return domain.ActionPermissions{CanCreate: true, CanRead: true, CanUpdate: true, CanDelete: true}, nil
	}
	trimmed := strings.Trim(uri, "/")
	withSlash := "/" + trimmed
	var c, rd, u, d int
	err := r.db.QueryRowContext(ctx,
		`SELECT a.c, a.r, a.u, a.d
		 FROM user_access_submenu a
		 JOIN user_sub_menu s ON s.id = a.submenu_id
		 WHERE a.role_id = ? AND (s.url = ? OR s.url = ?) LIMIT 1`,
		roleID, withSlash, trimmed).Scan(&c, &rd, &u, &d)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ActionPermissions{CanRead: true}, nil
	}
	if err != nil {
		return domain.ActionPermissions{}, err
	}
	return domain.ActionPermissions{
		CanCreate: c == 1,
		CanRead:   rd == 1,
		CanUpdate: u == 1,
		CanDelete: d == 1,
	}, nil
}

func scanSubMenus(rows *sql.Rows) ([]domain.SubMenu, error) {
	var out []domain.SubMenu
	for rows.Next() {
		var s domain.SubMenu
		var parent sql.NullInt64
		if err := rows.Scan(&s.ID, &s.MenuID, &parent, &s.Title, &s.URL, &s.Icon, &s.IsActive, &s.Sort); err != nil {
			return nil, err
		}
		if parent.Valid {
			p := int(parent.Int64)
			s.ParentID = &p
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func buildSubmenuTree(items []domain.SubMenu, parentID *int) []domain.SubMenu {
	var branch []domain.SubMenu
	for _, it := range items {
		match := (parentID == nil && it.ParentID == nil) ||
			(parentID != nil && it.ParentID != nil && *parentID == *it.ParentID)
		if match {
			id := it.ID
			it.Children = buildSubmenuTree(items, &id)
			branch = append(branch, it)
		}
	}
	return branch
}
