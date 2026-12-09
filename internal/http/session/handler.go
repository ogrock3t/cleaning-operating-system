package session

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"time"
	"unicode/utf8"

	"github.com/ogrock3t/cleaning-operating-system/internal/domain/account"
	"github.com/ogrock3t/cleaning-operating-system/internal/http/domainerror"
	"github.com/ogrock3t/cleaning-operating-system/internal/model"
	sessionusecase "github.com/ogrock3t/cleaning-operating-system/internal/usecase/session"
)

const cookieName = "cleanops_session"

type sessionContextKey struct{}

type Handler struct {
	service *sessionusecase.Service
	origin  string
	secure  bool
}

func New(service *sessionusecase.Service, publicURL *url.URL) *Handler {
	host := publicURL.Hostname()
	loopback := host == "localhost" || net.ParseIP(host).IsLoopback()
	return &Handler{
		service: service, origin: publicURL.Scheme + "://" + publicURL.Host,
		secure: publicURL.Scheme == "https" || !loopback,
	}
}

func (h *Handler) SignIn(w http.ResponseWriter, r *http.Request) {
	origins := r.Header.Values("Origin")
	if len(origins) != 1 || origins[0] != h.origin {
		writeCSRF(w, r)
		return
	}
	var input struct{ Login, Password string }
	if !domainerror.ReadJSON(w, r, &input) {
		return
	}
	if !account.ValidLogin(input.Login) || input.Password == "" || utf8.RuneCountInString(input.Password) > 128 {
		domainerror.Invalid(w, r, "Проверьте логин и пароль.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	session, token, err := h.service.SignIn(ctx, input.Login, input.Password, tokenFrom(r))
	if errors.Is(err, sessionusecase.ErrCredentials) {
		domainerror.Write(w, r, domainerror.Problem{Status: 401, Code: "INVALID_CREDENTIALS", Message: "Неверный логин или пароль."})
		return
	}
	if err != nil {
		domainerror.Server(w, r, err)
		return
	}
	http.SetCookie(w, h.cookie(token, session.ExpiresAt, 0))
	domainerror.JSON(w, http.StatusOK, session)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	domainerror.JSON(w, http.StatusOK, Current(r))
}

func (h *Handler) SignOut(w http.ResponseWriter, r *http.Request) {
	if err := h.service.SignOut(r.Context(), tokenFrom(r)); err != nil {
		domainerror.Server(w, r, err)
		return
	}
	http.SetCookie(w, h.cookie("", time.Unix(1, 0), -1))
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		session, err := h.service.Find(ctx, tokenFrom(r))
		if errors.Is(err, sessionusecase.ErrSession) {
			domainerror.Write(w, r, domainerror.Problem{Status: 401, Code: "UNAUTHENTICATED", Message: "Войдите в кабинет."})
			return
		}
		if err != nil {
			domainerror.Server(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, sessionContextKey{}, session)))
	})
}

func (h *Handler) RequireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.Header.Values("X-CSRF-Token")
		if len(values) != 1 || subtle.ConstantTimeCompare([]byte(values[0]), []byte(Current(r).CSRFToken)) != 1 {
			writeCSRF(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) RolePage(role string, page http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		session, err := h.service.Find(ctx, tokenFrom(r))
		switch {
		case errors.Is(err, sessionusecase.ErrSession):
			http.Redirect(w, r, "/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusSeeOther)
		case err != nil:
			http.Error(w, "Кабинет временно недоступен.", http.StatusServiceUnavailable)
		case session.User.Role != role:
			http.Error(w, "У вашей учётной записи нет доступа к этой странице.", http.StatusForbidden)
		default:
			page.ServeHTTP(w, r)
		}
	})
}

func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if Current(r).User.Role != "ADMIN" {
			domainerror.Write(w, r, domainerror.Problem{Status: 403, Code: "FORBIDDEN", Message: "Действие доступно администраторам."})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func RequireWorker(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user := Current(r).User
		if user.Role != "WORKER" || user.BuildingID == nil {
			domainerror.Write(w, r, domainerror.Problem{Status: 403, Code: "FORBIDDEN", Message: "Действие доступно сотрудникам."})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func Current(r *http.Request) model.Session {
	session, _ := r.Context().Value(sessionContextKey{}).(model.Session)
	return session
}

func tokenFrom(r *http.Request) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return cookie.Value
}

func writeCSRF(w http.ResponseWriter, r *http.Request) {
	domainerror.Write(w, r, domainerror.Problem{Status: 403, Code: "CSRF_FAILED", Message: "Обновите страницу и попробуйте ещё раз."})
}

func (h *Handler) cookie(value string, expires time.Time, maxAge int) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: value, Path: "/", Expires: expires, MaxAge: maxAge,
		HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteLaxMode}
}
