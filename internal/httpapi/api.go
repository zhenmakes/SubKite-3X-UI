// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"subkite.local/subscriptions/db"
	"subkite.local/subscriptions/internal/adapters/xui"
	"subkite.local/subscriptions/internal/auth"
	"subkite.local/subscriptions/internal/commerce"
	"subkite.local/subscriptions/internal/contract"
	"subkite.local/subscriptions/internal/panels"
	"subkite.local/subscriptions/internal/store"
)

type API struct {
	pool      *db.DB
	q         *store.Queries
	auth      *auth.Service
	orders    *commerce.Service
	setup     SetupConfig
	appSecret []byte
	panels    *panels.Service
}
type userKey struct{}

func New(pool *db.DB, accounts *auth.Service, orders *commerce.Service, appSecret []byte, setup ...SetupConfig) http.Handler {
	a := &API{pool: pool, q: store.New(pool), auth: accounts, orders: orders, appSecret: appSecret,
		panels: panels.New(pool, appSecret, xui.Client{}),
	}
	if len(setup) > 0 {
		a.setup = setup[0]
	}
	r := chi.NewRouter()
	r.Use(a.protect)
	r.Get("/healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.PingContext(ctx); err != nil {
			problem(w, 503, "unavailable", "数据库连接异常")
			return
		}
		respond(w, contract.Message{Message: "ok"}, nil)
	})
	r.Get("/sub/{token}", a.download)
	r.Post("/api/demo/receipt", a.receipt)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) { problem(w, 404, "not_found", "未找到该地址") })
	return contract.HandlerWithOptions(a, contract.ChiServerOptions{BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, _ error) {
			problem(w, 400, "invalid", "请求参数错误")
		}})
}

func (a *API) protect(next http.Handler) http.Handler {
	guard := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
		path := r.URL.Path
		if path == "/api/demo/receipt" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if r.Header.Get("X-Requested-With") != "XMLHttpRequest" || guard.Check(r) != nil {
				problem(w, 403, "forbidden", "请从本站重新提交")
				return
			}
		}
		if strings.HasPrefix(path, "/api/") && path != "/api/plans" && path != "/api/site" && path != "/api/setup" && !strings.HasPrefix(path, "/api/auth/") {
			user, err := a.auth.Current(r)
			if err != nil {
				fail(w, err)
				return
			}
			if strings.HasPrefix(path, "/api/admin/") && user.Role != "admin" && !(user.Role == "support" && supportRoute(r)) {
				problem(w, 403, "forbidden", "需要管理员权限")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), userKey{}, user))
		}
		next.ServeHTTP(w, r)
	})
}
func viewer(r *http.Request) auth.User {
	return r.Context().Value(userKey{}).(auth.User)
}
func respond(w http.ResponseWriter, value any, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}
func problem(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(contract.Error{Code: code, Message: msg})
}
func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, auth.ErrRegistrationClosed):
		problem(w, 403, "registration_closed", "本站已关闭注册，已有账号仍可登录")
	case errors.Is(err, auth.ErrInvalid):
		problem(w, 400, "invalid", "检查邮箱格式及密码长度，密码至少 8 个字符，最多 72 字节")
	case errors.Is(err, auth.ErrUnauthorized):
		problem(w, 401, "unauthorized", "请检查登录状态或账号密码")
	case errors.Is(err, auth.ErrRateLimit):
		problem(w, 429, "rate_limit", "请求过于频繁，请稍后重试")
	case errors.Is(err, auth.ErrConflict):
		problem(w, 409, "account_exists", "该邮箱已注册，请直接登录")
	case errors.Is(err, sql.ErrNoRows):
		problem(w, 404, "not_found", "记录不存在或链接已失效")
	case errors.Is(err, commerce.ErrSignature):
		problem(w, 401, "invalid_signature", "签名验证失败")
	case errors.Is(err, commerce.ErrInvalid):
		problem(w, 400, "invalid", "请检查提交内容")
	case errors.Is(err, commerce.ErrLinkConflict):
		problem(w, 409, "link_conflict", "链接已变更，请刷新订阅后重新确认")
	case errors.Is(err, commerce.ErrOrderingPaused):
		problem(w, 409, "ordering_paused", "本站已暂停新购、续费和加购，已有订单仍可处理")
	case errors.Is(err, commerce.ErrPlanChanged):
		problem(w, 409, "plan_changed", "套餐价格、权益或上架状态已变更，请关闭窗口并重新下单")
	case errors.Is(err, commerce.ErrConflict):
		problem(w, 409, "conflict", "状态已变化或重复请求的参数不一致，请刷新")
	case errors.Is(err, commerce.ErrDisabled):
		problem(w, 409, "restricted", "当前订阅状态不允许该操作")
	case errors.Is(err, commerce.ErrUnavailable):
		problem(w, 503, "unavailable", "线路信息暂不可用，请稍后重试")
	default:
		// Do not log request URLs, body, query parameters or raw database errors.
		slog.Error("request failed", "timeout", errors.Is(err, context.DeadlineExceeded))
		problem(w, 500, "internal", "服务暂时不可用，请稍后重试")
	}
}
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	typ, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if typ != "application/json" || d.Decode(v) != nil || d.Decode(new(any)) != io.EOF {
		problem(w, 400, "invalid", "请求格式不正确")
		return false
	}
	return true
}
func (a *API) Register(w http.ResponseWriter, r *http.Request) {
	ready, err := a.auth.Initialized(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if !ready {
		problem(w, 403, "setup_required", "请先完成首次安装")
		return
	}
	var body contract.Credentials
	if !readJSON(w, r, &body) {
		return
	}
	user, e := a.auth.Register(w, r, body.Email, body.Password)
	respond(w, user, e)
}
func (a *API) Login(w http.ResponseWriter, r *http.Request) {
	var body contract.Credentials
	if !readJSON(w, r, &body) {
		return
	}
	user, e := a.auth.Login(w, r, body.Email, body.Password)
	respond(w, user, e)
}
func (a *API) Logout(w http.ResponseWriter, r *http.Request) {
	respond(w, contract.Message{Message: "已退出"}, a.auth.Logout(w, r))
}
func (a *API) CurrentUser(w http.ResponseWriter, r *http.Request) { respond(w, viewer(r), nil) }
