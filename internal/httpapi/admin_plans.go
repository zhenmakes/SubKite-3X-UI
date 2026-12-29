// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/store"
)

const planColumns = "id,name,price_minor,currency,days,quota_bytes,topup_minor,topup_bytes,active,revision"
const gib int64 = 1 << 30

func scanPlan(row interface{ Scan(...any) error }) (store.Plan, error) {
	var p store.Plan
	err := row.Scan(&p.ID, &p.Name, &p.PriceMinor, &p.Currency, &p.Days, &p.QuotaBytes,
		&p.TopupMinor, &p.TopupBytes, &p.Active, &p.Revision)
	return p, err
}

func adminPlanDTO(p store.Plan) contract.AdminPlan {
	return contract.AdminPlan{ID: p.ID, Name: p.Name, PriceMinor: decimal(p.PriceMinor), Currency: p.Currency,
		Days: int(p.Days), QuotaBytes: decimal(p.QuotaBytes), TopupMinor: decimal(p.TopupMinor),
		TopupBytes: decimal(p.TopupBytes), Active: p.Active, Revision: decimal(int64(p.Revision)),
		Lines: []string{"日本", "美国"}}
}

func (a *API) AdminPlans(w http.ResponseWriter, r *http.Request) {
	adminList(w, r, a.pool.DB, "SELECT "+planColumns+" FROM plans ORDER BY active DESC,price_minor,id", func(rows *sql.Rows) (contract.AdminPlan, error) {
		p, err := scanPlan(rows)
		return adminPlanDTO(p), err
	})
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
		QuotaBytes: quota, TopupMinor: topup, TopupBytes: extra, Active: *input.Active}, ""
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
		Active: body.Active, Days: body.Days, Name: body.Name, PriceMinor: body.PriceMinor,
		QuotaBytes: body.QuotaBytes, Reason: body.Reason, TopupBytes: body.TopupBytes, TopupMinor: body.TopupMinor,
	})
}

func planSummary(p store.Plan) string {
	status := "下架"
	if p.Active {
		status = "在售"
	}
	return fmt.Sprintf("v%d %s %s %d分/%d天/%d GiB，加量 %d分/%d GiB",
		p.Revision, p.Name, status, p.PriceMinor, p.Days, p.QuotaBytes/gib, p.TopupMinor, p.TopupBytes/gib)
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
	ctx := r.Context()
	err := a.pool.InTx(ctx, func(tx *sql.Tx) error {
		if id == "" {
			plan.ID = uuid.NewString()
			plan.Revision = 1
			_, err := tx.ExecContext(ctx, `INSERT INTO plans (`+planColumns+`)
                VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, plan.ID, plan.Name, plan.PriceMinor, plan.Currency,
				plan.Days, plan.QuotaBytes, plan.TopupMinor, plan.TopupBytes, plan.Active, plan.Revision)
			if err != nil {
				return err
			}
			return adminLog(r, tx, plan.ID, "plan.created", why+" · "+planSummary(plan))
		}

		// All pending orders already have their own price and entitlement snapshot.
		// Use a compare-and-swap so two operators cannot overwrite each other's edits.
		prev, err := scanPlan(tx.QueryRowContext(ctx, "SELECT "+planColumns+" FROM plans WHERE id=$1", id))
		if err != nil {
			return err
		}
		if decimal(int64(prev.Revision)) != revision || prev.Currency != plan.Currency {
			return commerce.ErrConflict
		}
		plan.ID, plan.Revision = id, prev.Revision
		if plan == prev {
			return nil
		}
		action := "plan.updated"
		before := prev
		before.Active = plan.Active
		if before == plan {
			action = "plan.unpublished"
			if plan.Active {
				action = "plan.published"
			}
		}
		err = tx.QueryRowContext(ctx, `UPDATE plans SET name=$1,price_minor=$2,days=$3,
            quota_bytes=$4,topup_minor=$5,topup_bytes=$6,active=$7,revision=revision+1
            WHERE id=$8 AND revision=$9 RETURNING revision`, plan.Name, plan.PriceMinor, plan.Days,
			plan.QuotaBytes, plan.TopupMinor, plan.TopupBytes, plan.Active, id, prev.Revision).Scan(&plan.Revision)
		if errors.Is(err, sql.ErrNoRows) {
			return commerce.ErrConflict
		}
		if err != nil {
			return err
		}
		detail := why + " · " + planSummary(prev) + " → " + planSummary(plan)
		return adminLog(r, tx, id, action, detail)
	})
	if errors.Is(err, commerce.ErrConflict) {
		problem(w, 409, "conflict", "套餐已发生变化，请刷新后重新编辑")
		return
	}
	respond(w, adminPlanDTO(plan), err)
}
