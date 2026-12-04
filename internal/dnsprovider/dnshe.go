package dnsprovider

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const dnsheEndpoint = "https://api005.dnshe.com/index.php"

func init() {
	register(Meta{
		Name:         "dnshe",
		Title:        "DNSHE 免费域名",
		IDLabel:      "API Key",
		SecretLabel:  "API Secret",
		SupportsACME: true,
		DocURL:       "https://my.dnshe.com/knowledgebase/13/DNSHE-Free-Domain-API-User-Guide-V2.0.html?language=english",
	}, func(c Credentials, hc *http.Client) (Provider, error) {
		if err := requireCreds(c, true, true); err != nil {
			return nil, err
		}
		// DNSHE 通过自定义头传递两个凭据，禁止重定向携带它们访问其他地址。
		client := *hc
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
		return &dnshe{key: strings.TrimSpace(c.ID), secret: strings.TrimSpace(c.Secret), hc: &client, endpoint: dnsheEndpoint}, nil
	})
}

type dnshe struct {
	key, secret string
	hc          *http.Client
	endpoint    string
}

type dnsheDomain struct {
	ID   int64  `json:"id"`
	Name string `json:"full_domain"`
}

type dnsheRecord struct {
	ID       int64  `json:"id"`
	RemoteID string `json:"record_id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Content  string `json:"content"`
	TTL      int    `json:"ttl"`
	Status   string `json:"status"`
}

type dnsheResponse struct {
	Success    bool          `json:"success"`
	Error      string        `json:"error"`
	Message    string        `json:"message"`
	Subdomains []dnsheDomain `json:"subdomains"`
	Records    []dnsheRecord `json:"records"`
	Pagination struct {
		HasMore bool `json:"has_more"`
	} `json:"pagination"`
}

func (d *dnshe) call(ctx context.Context, method, endpoint, action string, query url.Values, payload any) (dnsheResponse, error) {
	if query == nil {
		query = make(url.Values)
	}
	query.Set("m", "domain_hub")
	query.Set("endpoint", endpoint)
	query.Set("action", action)
	var out dnsheResponse
	var body io.Reader
	if payload != nil {
		body = jsonBody(payload)
	}
	req, err := ctxReq(ctx, method, d.endpoint+"?"+query.Encode(), body)
	if err != nil {
		return out, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-API-Key", d.key)
	req.Header.Set("X-API-Secret", d.secret)
	if err := doJSON(d.hc, req, &out); err != nil {
		return out, d.safeError(action, err.Error())
	}
	if !out.Success {
		return out, d.safeError(action, strings.TrimSpace(out.Error+" "+out.Message))
	}
	return out, nil
}

func (d *dnshe) safeError(action, message string) error {
	message = redactSecret(redactSecret(message, d.key), d.secret)
	return fmt.Errorf("DNSHE %s: %s", action, truncate(message, 300))
}

func (d *dnshe) domainID(ctx context.Context, fqdn string) (int64, error) {
	// DNSHE 免费域名可能共享上级 DNS 区域。以账户里最接近记录名的已注册域名为准。
	var best dnsheDomain
	fqdn = dnsheName(fqdn)
	for page := 1; ; page++ {
		res, err := d.call(ctx, http.MethodGet, "subdomains", "list", url.Values{
			"page": {strconv.Itoa(page)}, "per_page": {"100"}, "status": {"active"}, "fields": {"id,full_domain"},
		}, nil)
		if err != nil {
			return 0, err
		}
		for _, item := range res.Subdomains {
			name := dnsheName(item.Name)
			if item.ID <= 0 || name == "" {
				continue
			}
			if fqdn == name {
				return item.ID, nil
			}
			if len(name) > len(best.Name) && strings.HasSuffix(fqdn, "."+name) {
				best = dnsheDomain{ID: item.ID, Name: name}
			}
		}
		if !res.Pagination.HasMore {
			break
		}
	}
	if best.ID == 0 {
		return 0, fmt.Errorf("DNSHE 账户下没有管理 %s 的启用域名", fqdn)
	}
	return best.ID, nil
}

func dnsheName(name string) string {
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(name), "."))
}

func (d *dnshe) records(ctx context.Context, id int64, fqdn, typ string) ([]dnsheRecord, error) {
	res, err := d.call(ctx, http.MethodGet, "dns_records", "list", url.Values{
		"subdomain_id": {strconv.FormatInt(id, 10)},
	}, nil)
	if err != nil {
		return nil, err
	}
	var records []dnsheRecord
	for _, record := range res.Records {
		if dnsheName(record.Name) == dnsheName(fqdn) && strings.EqualFold(record.Type, typ) {
			records = append(records, record)
		}
	}
	return records, nil
}

func (d *dnshe) Upsert(ctx context.Context, r Record) (string, error) {
	fqdn := r.FQDN()
	id, err := d.domainID(ctx, fqdn)
	if err != nil {
		return "", err
	}
	records, err := d.records(ctx, id, fqdn, r.Type)
	if err != nil {
		return "", err
	}
	if len(records) == 0 {
		if err := d.createRecord(ctx, id, r); err != nil {
			return "", err
		}
		return ActionCreated, nil
	}
	for _, record := range records {
		if sameValue(r.Type, record.Content, r.Value) && (r.TTL <= 0 || record.TTL == r.TTL) {
			return ActionUnchanged, nil
		}
	}
	if len(records) != 1 {
		return "", fmt.Errorf("DNSHE %s 有多条 %s 记录，无法确定要更新的记录", fqdn, r.Type)
	}
	payload, err := records[0].locator()
	if err != nil {
		return "", err
	}
	payload["content"] = r.Value
	if r.TTL > 0 {
		payload["ttl"] = r.TTL
	}
	if _, err := d.call(ctx, http.MethodPost, "dns_records", "update", nil, payload); err != nil {
		return "", err
	}
	return ActionUpdated, nil
}

func (d *dnshe) AddTXT(ctx context.Context, zone, sub, value string) error {
	fqdn := (Record{Zone: zone, Sub: sub}).FQDN()
	id, err := d.domainID(ctx, fqdn)
	if err != nil {
		return err
	}
	records, err := d.records(ctx, id, fqdn, "TXT")
	if err != nil {
		return err
	}
	if dnsheHasTXT(records, value) {
		return nil
	}
	err = d.createRecord(ctx, id, Record{Zone: zone, Sub: sub, Type: "TXT", Value: value, TTL: txtTTL})
	if err != nil && ctx.Err() == nil {
		// 写请求失败时记录可能已经落盘，先查询，避免重复提交。
		if current, lookupErr := d.records(ctx, id, fqdn, "TXT"); lookupErr == nil && dnsheHasTXT(current, value) {
			return nil
		}
	}
	return err
}

func (d *dnshe) createRecord(ctx context.Context, id int64, r Record) error {
	payload := map[string]any{"subdomain_id": id, "name": r.FQDN(), "type": r.Type, "content": r.Value}
	if r.TTL > 0 {
		payload["ttl"] = r.TTL
	}
	_, err := d.call(ctx, http.MethodPost, "dns_records", "create", nil, payload)
	return err
}

func dnsheHasTXT(records []dnsheRecord, value string) bool {
	for _, record := range records {
		if unquote(record.Content) == value && (record.Status == "" || record.Status == "active") {
			return true
		}
	}
	return false
}

func (d *dnshe) DeleteTXT(ctx context.Context, zone, sub, value string) error {
	fqdn := (Record{Zone: zone, Sub: sub}).FQDN()
	id, err := d.domainID(ctx, fqdn)
	if err != nil {
		return err
	}
	records, err := d.records(ctx, id, fqdn, "TXT")
	if err != nil {
		return err
	}
	for _, record := range records {
		if unquote(record.Content) != value {
			continue
		}
		payload, err := record.locator()
		if err != nil {
			return err
		}
		if _, err := d.call(ctx, http.MethodPost, "dns_records", "delete", nil, payload); err != nil {
			return err
		}
	}
	return nil
}

func (r dnsheRecord) locator() (map[string]any, error) {
	if r.ID > 0 {
		return map[string]any{"id": r.ID}, nil
	}
	if r.RemoteID != "" {
		return map[string]any{"record_id": r.RemoteID}, nil
	}
	return nil, fmt.Errorf("DNSHE 记录 %s 缺少记录 ID", r.Name)
}

var _ TXTProvider = (*dnshe)(nil)
