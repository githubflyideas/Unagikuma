package server

import (
	"io/fs"
	"net/http"
	"net/url"
	"strings"

	"github.com/githubflyideas/unagikuma/internal/app"
	"github.com/githubflyideas/unagikuma/internal/cluster"
)

func (s *Server) routes() {
	s.sessionRoutes()
	s.monitorRoutes()
	s.incidentRoutes()
	s.configRoutes()
	s.channelRoutes()
	s.systemRoutes()
	s.reportRoutes()
	s.pageRoutes()
	s.clusterRoutes()
	s.adminRoutes()
	s.streamRoute()
	s.publicRoutes()
	s.uiRoutes()
}

// sessionRoutes registers setup, sign-in and the session.
func (s *Server) sessionRoutes() {
	s.handle("GET /api/v1/setup/status", "", s.setupStatus)
	s.handle("POST /api/v1/setup", "", s.setup)
	s.handle("GET /api/v1/session", "read", s.sessionGet)
	s.handle("POST /api/v1/session", "", s.sessionLogin)
	s.handle("DELETE /api/v1/session", "read", s.sessionLogout)
	s.handle("PUT /api/v1/session/password", "read", s.changePassword)
	s.handle("POST /api/v1/session/2fa", "", s.session2FA)
	s.handle("GET /api/v1/session/2fa", "read", s.twofaStatus)
	s.handle("POST /api/v1/session/2fa/setup", "read", s.twofaSetup)
	s.handle("POST /api/v1/session/2fa/enable", "read", s.twofaEnable)
	s.handle("POST /api/v1/session/2fa/disable", "read", s.twofaDisable)
}

// monitorRoutes registers the overview and monitors.
func (s *Server) monitorRoutes() {
	s.handle("GET /api/v1/overview", "read", s.overview)
	s.handle("GET /api/v1/monitors", "read", s.monitors)
	s.handle("GET /api/v1/monitors/heartbeats", "read", s.heartbeats)
	s.handle("GET /api/v1/monitors/{name}", "read", s.monitorDetail)
	s.handle("GET /api/v1/monitors/{name}/latency", "read", s.monitorLatency)
	s.handle("GET /api/v1/monitors/{name}/timeline", "read", s.monitorTimeline)
	s.handle("GET /api/v1/monitors/{name}/push", "write", s.monitorPush)
	s.handle("POST /api/v1/monitors/{name}/push/rotate", "write", s.monitorPushRotate)
	s.handle("POST /api/v1/monitors", "write", s.monitorCreate)
	s.handle("POST /api/v1/monitors/bulk_delete", "write", s.monitorBulkDelete)
	s.handle("POST /api/v1/monitors/bulk_pause", "write", s.monitorBulkPause)
	s.handle("PUT /api/v1/monitors/{name}", "write", s.monitorUpdate)
	s.handle("DELETE /api/v1/monitors/{name}", "write", s.monitorDelete)
	s.handle("POST /api/v1/monitors/{name}/check", "ack", s.monitorCheck)
	s.handle("POST /api/v1/monitors/{name}/pause", "write", s.monitorPause)
	s.handle("POST /api/v1/probe", "write", s.probeOnce)
	s.handle("POST /api/v1/quickadd/parse", "read", s.quickadd)
	s.handle("POST /api/v1/monitors/same_check", "read", s.sameCheck)
}

// incidentRoutes registers incidents, events and notifications.
func (s *Server) incidentRoutes() {
	s.handle("GET /api/v1/history/sites", "read", s.historySites)
	s.handle("GET /api/v1/incidents", "read", s.incidents)
	s.handle("GET /api/v1/incidents/{id}/report", "read", s.incidentReport)
	s.handle("POST /api/v1/incidents/{id}/ack", "ack", s.incidentAck)
	s.handle("DELETE /api/v1/incidents/{id}/ack", "ack", s.incidentUnack)
	s.handle("POST /api/v1/incidents/{id}/silence", "ack", s.incidentSilence)
	s.handle("POST /api/v1/incidents/bulk", "ack", s.incidentBulk)
	s.handle("GET /api/v1/events", "read", s.events)
	s.handle("GET /api/v1/notifications", "read", s.notifications)
}

// configRoutes registers the configuration.
func (s *Server) configRoutes() {
	s.handle("GET /api/v1/config", "read", s.configGet)
	s.handle("PUT /api/v1/config", "write", adminOnly(s.configPut))
	s.handle("POST /api/v1/config/validate", "read", s.configValidate)
	s.handle("GET /api/v1/config/history", "read", s.configHistory)
	s.handle("GET /api/v1/config/diff", "read", s.configDiff)
	s.handle("POST /api/v1/config/rollback", "write", adminOnly(s.configRollback))
	s.handle("POST /api/v1/config/reload", "write", global(s.configReload))
}

// channelRoutes registers channels and policies.
func (s *Server) channelRoutes() {
	s.handle("GET /api/v1/channel_kinds", "read", s.channelKinds)
	s.handle("GET /api/v1/channels", "read", s.channels)
	s.handle("POST /api/v1/channels", "admin", global(s.channelSave))
	s.handle("DELETE /api/v1/channels/{name}", "admin", global(s.channelDelete))
	s.handle("POST /api/v1/channels/test", "admin", global(s.channelTest))
	s.handle("POST /api/v1/channels/preview", "admin", s.channelPreview)
	s.handle("POST /api/v1/channels/request_preview", "admin", s.channelRequestPreview)
	s.handle("GET /api/v1/periods", "read", s.periods)
	s.handle("POST /api/v1/periods", "admin", global(s.periodSave))
	s.handle("DELETE /api/v1/periods/{name}", "admin", global(s.periodDelete))
	s.handle("GET /api/v1/people", "read", s.people)
	s.handle("POST /api/v1/people", "admin", global(s.personSave))
	s.handle("PUT /api/v1/people/{id}", "admin", global(s.personSave))
	s.handle("DELETE /api/v1/people/{id}", "admin", global(s.personDelete))
	s.handle("POST /api/v1/people/{id}/left", "admin", global(s.personLeft))
	s.handle("POST /api/v1/people/{id}/status", "admin", global(s.personStatus))
	s.handle("POST /api/v1/people/{id}/report", "admin", global(s.personReport))
	s.handle("POST /api/v1/people/import", "admin", global(s.peopleImport))
	s.handle("POST /api/v1/people/lookup", "read", s.peopleLookup)
	s.handle("DELETE /api/v1/bounces", "admin", global(s.bounceClear))
	s.handle("GET /api/v1/regions", "read", s.regions)
	s.handle("POST /api/v1/regions", "admin", s.regionSave)
	s.handle("DELETE /api/v1/regions/{name}", "admin", s.regionDelete)
	s.handle("POST /api/v1/monitors/move", "admin", s.monitorsMove)
	s.handle("POST /api/v1/monitors/set", "admin", s.monitorsSet)
	s.handle("GET /api/v1/policies", "read", s.policies)
	s.handle("POST /api/v1/policies", "admin", global(s.policySave))
	s.handle("POST /api/v1/policies/{name}/test", "admin", global(s.policyTest))
	s.handle("POST /api/v1/policies/{name}/predict", "read", s.policyPredict)
}

// systemRoutes registers settings, preferences and the system.
func (s *Server) systemRoutes() {
	s.handle("GET /api/v1/tunables", "read", s.tunablesGet)
	s.handle("PUT /api/v1/tunables", "admin", s.tunablesPut)
	s.handle("GET /api/v1/keywords", "read", s.keywordsList)
	s.handle("GET /api/v1/monitor_options", "read", s.monitorOptions)
	s.handle("GET /api/v1/app_profiles", "read", s.appProfiles)
	s.handle("GET /api/v1/saved_alerts", "read", s.savedAlerts)
	s.handle("GET /api/v1/system", "read", s.system)
	s.handle("GET /api/v1/alert_channels", "read", s.alertChannelsGet)
	s.handle("PUT /api/v1/alert_channels", "admin", s.alertChannelsPut)
	s.handle("GET /api/v1/system/port", "admin", s.portGet)
	s.handle("PUT /api/v1/system/port", "admin", s.portPut)
	s.handle("POST /api/v1/system/restart", "admin", s.restart)
	s.handle("GET /api/v1/settings", "read", s.settingsGet)
	s.handle("GET /api/v1/settings/exit_countries", "admin", s.exitCities)
	s.handle("POST /api/v1/settings/exit_suggest", "admin", s.exitSuggest)
	s.handle("PUT /api/v1/settings", "admin", s.settingsPut)
	s.handle("POST /api/v1/settings/heartbeat/test", "admin", s.heartbeatTest)
	s.handle("POST /api/v1/settings/heartbeat/preview", "admin", s.heartbeatPreview)
	s.handle("GET /api/v1/preferences", "read", s.prefsGet)
	s.handle("PUT /api/v1/preferences", "read", s.prefsPut)
}

// reportRoutes registers hosts, reports and imports.
func (s *Server) reportRoutes() {
	s.handle("GET /api/v1/hosts", "read", s.hosts)
	s.handle("GET /api/v1/reports/availability", "read", s.availability)
	s.handle("GET /api/v1/reports/summary", "read", s.summary)
	s.handle("GET /api/v1/expiry", "read", s.expiry)
	s.handle("GET /api/v1/reports/daily", "read", global(s.dailyReport))
	s.handle("POST /api/v1/reports/daily/send", "write", global(s.sendDailyReport))
	s.handle("GET /api/v1/reports/weekly", "read", global(s.weeklyReport))
	s.handle("POST /api/v1/reports/weekly/send", "write", global(s.sendWeeklyReport))
	s.handle("POST /api/v1/import/{source}", "admin", s.kumaImport)
	s.handle("GET /api/v1/status_pages", "read", s.statusPages)
}

// pageRoutes registers status pages, branding, announcements and maintenance.
func (s *Server) pageRoutes() {
	s.handle("GET /api/v1/status_support", "admin", s.supportGet)
	s.handle("GET /api/v1/branding", "admin", s.brandGet)
	s.handle("PUT /api/v1/branding", "admin", s.brandPut)
	s.handle("PUT /api/v1/branding/{image}", "admin", requireRegistered(s, s.brandImagePut))
	s.handle("GET /api/v1/ssl", "admin", s.sslGet)
	s.handle("PUT /api/v1/ssl", "admin", s.sslPut)
	s.handle("GET /api/v1/ssl/cert", "admin", s.sslCertGet)
	s.handle("DELETE /api/v1/branding/{image}", "admin", requireRegistered(s, s.brandImageDelete))
	s.handle("PUT /api/v1/status_support", "admin", requireRegistered(s, s.supportPut))
	s.handle("PUT /api/v1/status_pages/{name}", "write", global(s.statusPageUpdate))
	s.handle("GET /api/v1/announcements", "read", s.announcements)
	s.handle("POST /api/v1/announcements", "write", global(s.announcementCreate))
	s.handle("PUT /api/v1/announcements/{id}", "write", global(s.announcementUpdate))
	s.handle("DELETE /api/v1/announcements/{id}", "write", global(s.announcementDelete))
	s.handle("GET /api/v1/maintenance", "read", s.maintList)
	s.handle("POST /api/v1/maintenance", "write", s.maintSave)
	s.handle("DELETE /api/v1/maintenance/{name}", "write", s.maintDelete)
	s.handle("POST /api/v1/cluster/join_codes", "admin", s.joinCode)
}

// clusterRoutes registers the cluster and its nodes.
func (s *Server) clusterRoutes() {
	s.handle("POST /api/v1/cluster/join", "admin", s.clusterJoin)
	s.handle("GET /api/v1/cluster/agent", "read", s.clusterAgent)
	s.handle("DELETE /api/v1/cluster/agent", "admin", s.clusterLeave)
	s.handle("POST /api/v1/cluster/promote", "admin", s.clusterPromote)
	s.handle("GET /api/v1/cluster/site_local", "admin", s.siteLocal)
	s.handle("GET /api/v1/cluster/diverged", "admin", s.diverged)
	s.handle("DELETE /api/v1/cluster/diverged/{id}", "admin", s.divergedDismiss)
	s.handle("PUT /api/v1/cluster/site_local", "admin", s.siteLocalSave)
	s.handle("POST /api/v1/nodes/{name}/handover", "admin", s.nodeHandover)
	s.handle("GET /api/v1/nodes", "read", s.nodesList)
	s.handle("POST /api/v1/nodes", "admin", s.nodeAdd)
	s.handle("POST /api/v1/nodes/{name}/token", "admin", s.nodeToken)
	s.handle("DELETE /api/v1/nodes/{name}/token", "admin", s.nodeRevoke)
	s.handle("DELETE /api/v1/nodes/{name}", "admin", s.nodeDelete)
	s.handle("PUT /api/v1/nodes/{name}", "admin", s.nodeUpdate)
	s.handle("GET /api/v1/users", "admin", s.usersList)
	s.handle("GET /api/v1/scripts", "read", s.scripts)
}

// adminRoutes registers accounts, tokens, secrets, audit, licence, backup and the public UI data.
func (s *Server) adminRoutes() {
	s.handle("GET /api/v1/audit", "admin", requireRegistered(s, s.auditLog))
	s.handle("GET /api/v1/audit/export", "admin", requireRegistered(s, s.auditExport))
	s.handle("GET /api/v1/audit/verify", "admin", requireRegistered(s, s.auditVerify))
	s.handle("GET /api/v1/license", "read", s.licenseGet)
	s.handle("PUT /api/v1/license", "admin", s.licensePut)
	s.handle("DELETE /api/v1/license", "admin", s.licenseDelete)
	s.handle("POST /api/v1/users", "admin", s.userCreate)
	s.handle("PUT /api/v1/users/{id}", "admin", s.userUpdate)
	s.handle("DELETE /api/v1/users/{id}", "admin", s.userDelete)
	s.handle("DELETE /api/v1/users/{id}/2fa", "admin", s.userTwofaReset)
	s.handle("GET /api/v1/tokens", "admin", s.tokensList)
	s.handle("POST /api/v1/tokens", "admin", s.tokenCreate)
	s.handle("DELETE /api/v1/tokens/{id}", "admin", s.tokenDelete)
	s.handle("GET /api/v1/secrets", "admin", s.secretsList)
	s.handle("PUT /api/v1/secrets/{name}", "admin", s.secretPut)
	s.handle("DELETE /api/v1/secrets/{name}", "admin", s.secretDelete)
	s.handle("GET /api/v1/backup", "admin", s.backup)
	s.handle("POST /api/v1/backup", "admin", s.backup)
	s.handle("GET /api/v1/restore", "admin", s.restoreStatus)
	s.handle("POST /api/v1/restore", "admin", s.restoreStage)
	s.handle("DELETE /api/v1/restore", "admin", s.restoreCancel)
	s.handle("GET /api/v1/languages", "", s.languages)
	s.handleRaw("GET /api/v1/i18n/{lang}", "", http.HandlerFunc(s.catalog))
	s.handleRaw("GET /api/v1/brand", "", http.HandlerFunc(s.brandPublic))
	s.handleRaw("GET /api/v1/branding/{image}/preview", "", http.HandlerFunc(s.brandImagePreview))
	s.handleRaw("GET /api/v1/openapi.json", "", http.HandlerFunc(s.openAPISpec))
}

// streamRoute registers the live stream.
func (s *Server) streamRoute() {
	s.handleRaw("GET /api/v1/stream", "read", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ai, err := s.authenticate(r)
		if err != nil {
			writeError(w, err)
			return
		}
		// Every account but an administrator's goes through the group
		// filter, which follows configuration changes: one added to a
		// group while connected starts seeing only that group's events at once.
		alive := func() bool { _, err := s.authenticate(r); return err == nil }
		if ai.group != nil {
			s.hub.ServeFiltered(w, r, s.groupStream(ai.role, ai.groups), alive)
			return
		}
		s.hub.ServeFiltered(w, r, nil, alive)
	}))
}

// publicRoutes registers public endpoints and the cluster protocol.
func (s *Server) publicRoutes() {
	s.handleRaw("GET /healthz", "", http.HandlerFunc(s.healthz))
	s.handleRaw("GET /metrics", "read", http.HandlerFunc(s.metrics))
	s.mux.HandleFunc("GET "+cluster.ConnectPath, s.agentConnect)
	s.mux.HandleFunc("GET "+app.SiteObservationPath, s.app.ServeSiteObservations)
	s.mux.HandleFunc("POST "+app.SiteIncidentActionPath, s.app.ServeSiteIncidentAction)
	s.mux.HandleFunc("POST "+app.PeerRecheckPath, s.app.ServePeerRecheck)
	s.mux.HandleFunc("GET "+cluster.StatePath, s.agentState)
	s.mux.HandleFunc("GET "+cluster.MergePath, s.agentMerge)
	s.mux.HandleFunc("POST "+cluster.MergePath, s.agentMerge)
	s.mux.HandleFunc("POST "+cluster.DivergedPath, s.agentDiverged)
	s.mux.HandleFunc("GET "+cluster.ReachPath, func(w http.ResponseWriter, r *http.Request) {
		cluster.ServeReach(w, r, s.app.ReachKey(), s.now, s.app.FullReachView)
	})
	s.mux.HandleFunc("POST "+cluster.RetirePath, s.agentRetire)
	s.mux.HandleFunc("POST "+cluster.RejoinOfferPath, s.agentRejoinOffer)
	s.mux.HandleFunc("POST "+cluster.JoinPath, s.agentJoin)
	s.handleRaw("GET /api/v1/status/{name}", "", http.HandlerFunc(s.statusPageJSON))
	s.handleRaw("POST /api/v1/status/{name}/subscribe", "", http.HandlerFunc(s.subscribe))
	s.handleRaw("POST /api/v1/status/{name}/confirm", "", http.HandlerFunc(s.subscription))
	s.handleRaw("POST /api/v1/status/{name}/unsubscribe", "", http.HandlerFunc(s.subscription))
	s.handleRaw("GET /status/{name}/feed.atom", "", http.HandlerFunc(s.feed))
	s.handleRaw("GET /badge/{monitor}/{kind}", "", http.HandlerFunc(s.badge))
	for _, p := range []string{"/api/push/{token}", "/push/{token}"} {
		s.handleRaw("GET "+p, "", http.HandlerFunc(s.pushHandler))
		s.handleRaw("POST "+p, "", http.HandlerFunc(s.pushHandler))
	}
	s.mux.Handle("GET /api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, notFound("endpoint"))
	}))
}

// uiRoutes registers the web UI.
func (s *Server) uiRoutes() {
	// The device link is served whether or not the web files are.
	s.mux.Handle("GET /device", http.HandlerFunc(s.deviceLink))
	if s.opts.Web == nil {
		return
	}
	files := http.FileServerFS(s.opts.Web)
	s.mux.Handle("GET /", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { s.serveUI(files, w, r) }))
}

// redirectDefaultPage sends /status, the address given from the first
// start, to the first STATUSPAGE record once records exist (the default
// page is gone then), so links and bookmarks to it keep working. The
// redirect is relative, so it holds behind a proxy's path prefix too.
func (s *Server) redirectDefaultPage(w http.ResponseWriter, r *http.Request, p string) bool {
	pages := s.app.EffectiveConfig().StatusPages
	if len(pages) == 0 || s.domainPage(r) != nil || s.statusPage(defaultPageName) != nil {
		return false
	}
	name := strings.Trim(strings.TrimPrefix(pages[0].Path, "/status"), "/")
	if name == "" {
		name = pages[0].Name
	}
	target := "status/" + url.PathEscape(name)
	if p == "status/" {
		target = url.PathEscape(name)
	}
	// Written by hand: http.Redirect would make the path absolute.
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Location", target)
	w.WriteHeader(http.StatusFound)
	return true
}

// serveUI serves the console, the status pages, the wall screen and the
// summary, and the UI's files.
func (s *Server) serveUI(files http.Handler, w http.ResponseWriter, r *http.Request) {
	p := strings.TrimPrefix(r.URL.Path, "/")
	if (p == "status" || p == "status/") && s.redirectDefaultPage(w, r, p) {
		return
	}
	if p == "status" || strings.HasPrefix(p, "status/") && !strings.Contains(strings.TrimPrefix(p, "status/"), ".") {
		if s.serveStatusHTML(w, r, strings.Trim(strings.TrimPrefix(strings.TrimPrefix(p, "status"), "/"), "/")) {
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/status.html"
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r2)
		return
	}
	if p == "wall" || p == "wall/" || p == "summary" || p == "summary/" {
		// The wall screen and the managers' summary; they read the
		// API with a token from the URL fragment, which never
		// reaches this server.
		w.Header().Set("Referrer-Policy", "no-referrer")
		if s.serveStyledShell(w, r, strings.Trim(p, "/")+".html") {
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = "/" + strings.Trim(p, "/") + ".html"
		files.ServeHTTP(w, r2)
		return
	}
	if s.serveBranded(w, r, p) {
		return
	}
	if p == "" || p == "index.html" {
		if s.serveShell(w, r, "index.html") {
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
	} else if _, err := fs.Stat(s.opts.Web, p); err != nil {
		writeError(w, notFound("page"))
		return
	} else if strings.HasPrefix(p, "vendor/") {
		w.Header().Set("Cache-Control", "public, max-age=86400")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	files.ServeHTTP(w, r)
}
