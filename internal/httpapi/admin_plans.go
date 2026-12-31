// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/lines"
	"subkite.local/subscriptions/internal/store"
)

const planColumns = "id,name,price_minor,currency,days,quota_bytes,topup_minor,topup_bytes,active,revision,auto_delivery"
const gib int64 = 1 << 30

var errAutoPlanUnavailable = errors.New("automatic delivery unavailable")

func scanPlan(row interface{ Scan(...any) error }) (store.Plan, error) {
	var p store.Plan
	err := row.Scan(&p.ID, &p.Name, &p.PriceMinor, &p.Currency, &p.Days, &p.QuotaBytes,
		&p.TopupMinor, &p.TopupBytes, &p.Active, &p.Revision, &p.AutoDelivery)
	return p, err
}

func adminPlanDTO(p store.Plan, codes, names []string) contract.AdminPlan {
	plan := contract.AdminPlan{ID: p.ID, Name: p.Name, PriceMinor: decimal(p.PriceMinor), Currency: p.Currency,
		Days: int(p.Days), QuotaBytes: decimal(p.QuotaBytes), TopupMinor: decimal(p.TopupMinor),
		TopupBytes: decimal(p.TopupBytes), Active: p.Active, Revision: decimal(int64(p.Revision)),
		Lines: names, LineCodes: codes}
	if p.AutoDelivery {
		plan.AutoDelivery = new(true)
	}
	return plan
}

// Read prices, revisions and ordered line labels from a single statement.
// A catalog edit cannot mix labels from one version with prices from another.
func (a *API) catalog(ctx context.Context, admin bool) ([]contract.AdminPlan, error) {
	query := `SELECT p.id,p.name,p.price_minor,p.currency,p.days,p.quota_bytes,p.topup_minor,p.topup_bytes,
   p.active,p.revision,p.auto_delivery,l.code,l.name,COALESCE(l.panel_id,''),COALESCE(l.inbound_id,0) FROM plans p
   JOIN plan_lines pl ON pl.plan_id=p.id JOIN service_lines l ON pl.line_code=l.code`
	var available func(string, int) bool
	if !admin {
		// The public catalog is a hint only. Creation rechecks the selected
		// endpoints inside the order transaction without contacting a panel.
		available = a.autoLines(ctx)
		query += ` WHERE p.active AND NOT EXISTS (SELECT 1 FROM plan_lines link
      JOIN service_lines item ON link.line_code=item.code WHERE link.plan_id=p.id AND NOT item.enabled)`
	}
	rows, err := a.pool.QueryContext(ctx, query+" ORDER BY p.active DESC,p.price_minor,p.id,pl.position")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]contract.AdminPlan, 0)
	unavailable := make(map[string]bool)
	for rows.Next() {
		var p store.Plan
		var code, name, panel string
		var inbound int
		if err := rows.Scan(&p.ID, &p.Name, &p.PriceMinor, &p.Currency, &p.Days, &p.QuotaBytes, &p.TopupMinor, &p.TopupBytes,
			&p.Active, &p.Revision, &p.AutoDelivery, &code, &name, &panel, &inbound); err != nil {
			return nil, err
		}
		if !admin && p.AutoDelivery && !available(panel, inbound) {
			unavailable[p.ID] = true
		}
		if len(out) == 0 || out[len(out)-1].ID != p.ID {
			out = append(out, adminPlanDTO(p, nil, nil))
		}
		target := &out[len(out)-1]
		target.LineCodes = append(target.LineCodes, code)
		target.Lines = append(target.Lines, name)
	}
	return slices.DeleteFunc(out, func(p contract.AdminPlan) bool { return unavailable[p.ID] }), rows.Err()
}

func (a *API) AdminPlans(w http.ResponseWriter, r *http.Request) {
	plans, err := a.catalog(r.Context(), true)
	respond(w, plans, err)
}

func validSelection(codes []string) bool {
	if len(codes) < 1 || len(codes) > lines.Max {
		return false
	}
	seen := make(map[string]bool, len(codes))
	for _, code := range codes {
		if !lines.ValidCode(code) || seen[code] {
			return false
		}
		seen[code] = true
	}
	return true
}

func planCodes(ctx context.Context, tx *sql.Tx, id string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, "SELECT line_code FROM plan_lines WHERE plan_id=$1 ORDER BY position", id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var code string
		if err := rows.Scan(&code); err != nil {
			return nil, err
		}
		out = append(out, code)
	}
	return out, rows.Err()
}

func resolveSelection(ctx context.Context, tx *sql.Tx, codes, previous []string, active bool) ([]string, error) {
	if len(codes) == 0 {
		return nil, errLineUnavailable
	}
	names := make([]string, len(codes))
	for i, code := range codes {
		var enabled bool
		err := tx.QueryRowContext(ctx, "SELECT name,enabled FROM service_lines WHERE code=$1", code).Scan(&names[i], &enabled)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, errLineUnavailable
		}
		if err != nil {
			return nil, err
		}
		if !enabled && (active || !slices.Contains(previous, code)) {
			return nil, errLineUnavailable
		}
	}
	return names, nil
}

func replaceSelection(ctx context.Context, tx *sql.Tx, planID string, codes []string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM plan_lines WHERE plan_id=$1", planID); err != nil {
		return err
	}
	for i, code := range codes {
		if _, err := tx.ExecContext(ctx, "INSERT INTO plan_lines(plan_id,line_code,position) VALUES ($1,$2,$3)", planID, code, i+1); err != nil {
			return err
		}
	}
	return nil
}

func positiveDecimal(raw string, max int64) int64 {
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 1 || n > max || decimal(n) != raw {
		return 0
	}
	return n
}

func validatePlan(input contract.PlanInput) (store.Plan, string) {
	name := strings.TrimSpace(input.Name)
	if name == "" || utf8.RuneCountInString(name) > 48 || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return store.Plan{}, "套餐名称须为 1 至 48 个字且不能包含控制字符"
	}
	if input.Days < 1 || input.Days > 3660 || input.Active == nil {
		return store.Plan{}, "请指定上架状态和 1 至 3660 天的有效期"
	}
	price, topup := positiveDecimal(input.PriceMinor, 99999999), positiveDecimal(input.TopupMinor, 99999999)
	if price == 0 || topup == 0 {
		return store.Plan{}, "套餐与流量包价格须在 0.01 至 999999.99 元之间"
	}
	quota, extra := positiveDecimal(input.QuotaBytes, 1<<50), positiveDecimal(input.TopupBytes, 1<<50)
	if quota == 0 || quota%gib != 0 || extra == 0 || extra%gib != 0 {
		return store.Plan{}, "套餐与流量包额度须为 1 至 1048576 之间的整数 GiB"
	}
	return store.Plan{Name: name, PriceMinor: price, Currency: "CNY", Days: int32(input.Days),
		QuotaBytes: quota, TopupMinor: topup, TopupBytes: extra, Active: *input.Active,
		AutoDelivery: input.AutoDelivery != nil && *input.AutoDelivery}, ""
}

func (a *API) CreatePlan(w http.ResponseWriter, r *http.Request) {
	var body contract.PlanInput
	if !readJSON(w, r, &body) {
		return
	}
	a.savePlan(w, r, "", "", body)
}

func (a *API) UpdatePlan(w http.ResponseWriter, r *http.Request, id string) {
	var body contract.PlanUpdate
	if !readJSON(w, r, &body) {
		return
	}
	if id == "" || strings.ContainsRune(id, 0) || positiveDecimal(body.Revision, 1<<31-1) == 0 {
		fail(w, commerce.ErrInvalid)
		return
	}
	a.savePlan(w, r, id, body.Revision, contract.PlanInput{
		AutoDelivery: body.AutoDelivery,
		LineCodes:    body.LineCodes, Active: body.Active, Days: body.Days, Name: body.Name, PriceMinor: body.PriceMinor,
		QuotaBytes: body.QuotaBytes, Reason: body.Reason, TopupBytes: body.TopupBytes, TopupMinor: body.TopupMinor,
	})
}

func planSummary(p store.Plan) string {
	status := "下架"
	if p.Active {
		status = "在售"
	}
	mode := "本地交付"
	if p.AutoDelivery {
		mode = "3X-UI 自动交付"
	}
	return fmt.Sprintf("v%d %s %s %d分/%d天/%d GiB，加量 %d分/%d GiB，%s",
		p.Revision, p.Name, status, p.PriceMinor, p.Days, p.QuotaBytes/gib, p.TopupMinor, p.TopupBytes/gib, mode)
}

func (a *API) validateAutoPlan(ctx context.Context, tx *sql.Tx, codes []string) error {
	if a.orders == nil {
		return errAutoPlanUnavailable
	}
	err := a.orders.ValidateAutoPlan(ctx, tx, codes)
	if errors.Is(err, commerce.ErrDisabled) || errors.Is(err, commerce.ErrUnavailable) {
		return errAutoPlanUnavailable
	}
	return err
}

func (a *API) savePlan(w http.ResponseWriter, r *http.Request, id, revision string, input contract.PlanInput) {
	why := adminReason(w, input.Reason)
	if why == "" {
		return
	}
	plan, msg := validatePlan(input)
	if msg != "" {
		problem(w, 400, "invalid", msg)
		return
	}
	if input.LineCodes != nil && !validSelection(*input.LineCodes) || id == "" && plan.AutoDelivery && input.LineCodes == nil {
		problem(w, 400, "invalid", "请选择 1 至 16 条不重复的线路")
		return
	}
	ctx := r.Context()
	var saved contract.AdminPlan
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		if err := a.lockCatalog(ctx, tx); err != nil {
			return err
		}
		var prev store.Plan
		var old []string
		var err error
		if id != "" {
			prev, err = scanPlan(tx.QueryRowContext(ctx, "SELECT "+planColumns+" FROM plans WHERE id=$1", id))
			if err != nil {
				return err
			}
			if decimal(int64(prev.Revision)) != revision || prev.Currency != plan.Currency ||
				(prev.AutoDelivery && input.AutoDelivery == nil) {
				return commerce.ErrConflict
			}
			old, err = planCodes(ctx, tx, id)
			if err != nil {
				return err
			}
		}
		codes := old
		if input.LineCodes != nil {
			codes = *input.LineCodes
		} else if id == "" {
			// Preserve the initial selection for clients predating line management.
			codes = []string{"JP", "US"}
		}
		names, err := resolveSelection(ctx, tx, codes, old, plan.Active)
		if err != nil {
			return err
		}
		// Keep unpublishing possible during outages without allowing a new
		// automatic binding to bypass the resource check on an inactive plan.
		if plan.AutoDelivery && (plan.Active || !prev.AutoDelivery || !slices.Equal(codes, old)) {
			if err = a.validateAutoPlan(ctx, tx, codes); err != nil {
				return err
			}
		}
		action := "plan.created"
		detail := why + " · "
		if id == "" {
			plan.ID, plan.Revision = uuid.NewString(), 1
			_, err = tx.ExecContext(ctx, `INSERT INTO plans (`+planColumns+`)
      VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, plan.ID, plan.Name, plan.PriceMinor, plan.Currency,
				plan.Days, plan.QuotaBytes, plan.TopupMinor, plan.TopupBytes, plan.Active, plan.Revision, plan.AutoDelivery)
		} else {
			plan.ID, plan.Revision = id, prev.Revision
			if plan == prev && slices.Equal(codes, old) {
				saved = adminPlanDTO(plan, codes, names)
				return nil
			}
			action = "plan.updated"
			before := prev
			before.Active = plan.Active
			if before == plan && slices.Equal(codes, old) {
				action = "plan.unpublished"
				if plan.Active {
					action = "plan.published"
				}
			}
			err = tx.QueryRowContext(ctx, `UPDATE plans SET name=$1,price_minor=$2,days=$3,
     quota_bytes=$4,topup_minor=$5,topup_bytes=$6,active=$7,auto_delivery=$8,revision=revision+1
     WHERE id=$9 AND revision=$10 RETURNING revision`, plan.Name, plan.PriceMinor, plan.Days,
				plan.QuotaBytes, plan.TopupMinor, plan.TopupBytes, plan.Active, plan.AutoDelivery, id, prev.Revision).Scan(&plan.Revision)
			if errors.Is(err, sql.ErrNoRows) {
				return commerce.ErrConflict
			}
			detail += planSummary(prev) + " [" + strings.Join(old, ",") + "] → "
		}
		if err != nil {
			return err
		}
		if !slices.Equal(codes, old) {
			if err = replaceSelection(ctx, tx, plan.ID, codes); err != nil {
				return err
			}
		}
		saved = adminPlanDTO(plan, codes, names)
		return adminLog(r, tx, plan.ID, action, detail+planSummary(plan)+" ["+strings.Join(codes, ",")+"]")
	})
	switch {
	case errors.Is(err, commerce.ErrConflict):
		problem(w, 409, "conflict", "套餐已发生变化，请刷新后重新编辑")
	case errors.Is(err, errLineUnavailable):
		problem(w, 409, "line_unavailable", "线路已被移除或停用，请重新选择")
	case errors.Is(err, errAutoPlanUnavailable):
		problem(w, 409, "auto_delivery_unavailable", "自动交付要求所有线路绑定指定主控的可用 VLESS 入站，请检查配置并同步资源")
	default:
		respond(w, saved, err)
	}
}
