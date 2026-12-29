// SPDX-License-Identifier: MIT

package main

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"strings"
	"testing"

	alidns "github.com/alibabacloud-go/alidns-20150109/v4/client"
	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/tea"
	"github.com/stretchr/testify/assert"
)

func newTestAliDNS(t *testing.T) *AliDNS {
	accessKeyId := os.Getenv("WEBHOOK_ACCESS_KEY_ID")
	accessKeySecret := os.Getenv("WEBHOOK_ACCESS_KEY_SECRET")
	if len(accessKeyId) == 0 || len(accessKeySecret) == 0 {
		t.Skipf("no accessKeyId or accessKeySecret set")
	}

	cli, err := alidns.NewClient(&openapi.Config{
		Endpoint:        tea.String("dns.aliyuncs.com"),
		AccessKeyId:     tea.String(accessKeyId),
		AccessKeySecret: tea.String(accessKeySecret),
	})
	if assert.NoError(t, err) {
		return &AliDNS{cli: cli}
	}

	return nil
}

func randomDNSRecord(t *testing.T) (string, string) {
	domainName := os.Getenv("WEBHOOK_DOMAIN_NAME")
	if len(domainName) == 0 {
		t.Skipf("no domain name set")
	}

	subDomain := make([]byte, 4)
	if _, err := io.ReadFull(rand.Reader, subDomain); assert.NoError(t, err) {
		return hex.EncodeToString(subDomain) + "." + domainName + ".", domainName + "."
	}
	return "", ""
}

func TestAliDNS_AddRecord(t *testing.T) {
	if c := newTestAliDNS(t); c != nil {
		t.Run("not exists", func(t *testing.T) {
			if fqdn, zone := randomDNSRecord(t); len(fqdn) != 0 {
				err := c.AddRecord(fqdn, zone, "foobar")
				if assert.NoError(t, err) {
					_ = c.DeleteRecord(fqdn, zone, "foobar")
				}
			}
		})

		t.Run("same value", func(t *testing.T) {
			if fqdn, zone := randomDNSRecord(t); len(fqdn) != 0 {
				err := c.AddRecord(fqdn, zone, "foobar")
				if assert.NoError(t, err) {
					// add record again
					err = c.AddRecord(fqdn, zone, "foobar")
					if assert.NoError(t, err) {
						_ = c.DeleteRecord(fqdn, zone, "foobar")
					}
				}
			}
		})

		t.Run("different value", func(t *testing.T) {
			if fqdn, zone := randomDNSRecord(t); len(fqdn) != 0 {
				err := c.AddRecord(fqdn, zone, "foobar")
				if assert.NoError(t, err) {
					defer c.DeleteRecord(fqdn, zone, "foobar")
					if assert.NoError(t, c.AddRecord(fqdn, zone, "updated")) {
						assert.NoError(t, c.DeleteRecord(fqdn, zone, "updated"))
					}
				}
			}
		})
	}
}

func TestAliDNS_DeleteRecord(t *testing.T) {
	if c := newTestAliDNS(t); c != nil {
		t.Run("not exists", func(t *testing.T) {
			if fqdn, zone := randomDNSRecord(t); len(fqdn) != 0 {
				err := c.DeleteRecord(fqdn, zone, "foobar")
				assert.NoError(t, err)
			}
		})

		t.Run("exists", func(t *testing.T) {
			if fqdn, zone := randomDNSRecord(t); len(fqdn) != 0 {
				err := c.AddRecord(fqdn, zone, "foobar")
				if assert.NoError(t, err) {
					assert.NoError(t, c.DeleteRecord(fqdn, zone, "foobar"))
				}
			}
		})
	}
}

type fakeRecords struct {
	t       *testing.T
	records []*alidns.DescribeDomainRecordsResponseBodyDomainRecordsRecord
}

func (f *fakeRecords) DescribeDomainRecords(req *alidns.DescribeDomainRecordsRequest) (*alidns.DescribeDomainRecordsResponse, error) {
	assert.Equal(f.t, "example.test", tea.StringValue(req.DomainName))
	assert.Equal(f.t, "_acme-challenge", tea.StringValue(req.RRKeyWord))
	assert.Equal(f.t, DNSRecordType, tea.StringValue(req.Type))
	assert.Equal(f.t, "target", tea.StringValue(req.ValueKeyWord))
	assert.Equal(f.t, CombinationSearch, tea.StringValue(req.SearchMode))
	var matches []*alidns.DescribeDomainRecordsResponseBodyDomainRecordsRecord
	for _, record := range f.records {
		if record != nil && record.RR != nil && record.Type != nil && record.Value != nil &&
			strings.EqualFold(*record.RR, tea.StringValue(req.RRKeyWord)) &&
			*record.Type == tea.StringValue(req.Type) &&
			strings.EqualFold(*record.Value, tea.StringValue(req.ValueKeyWord)) {
			matches = append(matches, record)
		}
	}
	body := new(alidns.DescribeDomainRecordsResponseBody)
	body.SetTotalCount(int64(len(matches)))
	// Simulate case-insensitive COMBINATION matching and one result per page.
	i := *req.PageNumber - 1
	if i < int64(len(matches)) {
		body.DomainRecords = new(alidns.DescribeDomainRecordsResponseBodyDomainRecords)
		body.DomainRecords.Record = matches[i : i+1]
	}
	return &alidns.DescribeDomainRecordsResponse{Body: body}, nil
}

func (f *fakeRecords) AddDomainRecord(req *alidns.AddDomainRecordRequest) (*alidns.AddDomainRecordResponse, error) {
	f.records = append(f.records, &alidns.DescribeDomainRecordsResponseBodyDomainRecordsRecord{
		RR: req.RR, Type: req.Type, Value: req.Value, RecordId: tea.String("added"),
	})
	return &alidns.AddDomainRecordResponse{}, nil
}

func (f *fakeRecords) DeleteDomainRecord(req *alidns.DeleteDomainRecordRequest) (*alidns.DeleteDomainRecordResponse, error) {
	for i, record := range f.records {
		if *record.RecordId == *req.RecordId {
			f.records = append(f.records[:i], f.records[i+1:]...)
			break
		}
	}
	return &alidns.DeleteDomainRecordResponse{}, nil
}

func TestAliDNS_SharedTXT(t *testing.T) {
	const zone = "example.test."
	const rr = "_acme-challenge"
	const fqdn = rr + "." + zone
	type record = alidns.DescribeDomainRecordsResponseBodyDomainRecordsRecord
	other := []*record{
		new(record).SetRR(rr).SetType("TXT").SetValue("TARGET").SetRecordId("id-case-variant"),
		new(record).SetRR("different").SetType("TXT").SetValue("target").SetRecordId("id-other-rr"),
		new(record).SetRR(rr).SetType("CNAME").SetValue("target").SetRecordId("id-other-type"),
		new(record).SetRR(rr).SetType("TXT").SetValue("other").SetRecordId("id-other-value"),
	}
	client := &fakeRecords{t: t, records: append([]*record(nil), other...)}
	dns := &AliDNS{cli: client}
	assert.NoError(t, dns.AddRecord(fqdn, zone, "target"))
	assert.NoError(t, dns.AddRecord(fqdn, zone, "target"))
	assert.Len(t, client.records, len(other)+1)
	assert.Equal(t, "id-case-variant", tea.StringValue(client.records[0].RecordId))
	assert.Equal(t, "added", tea.StringValue(client.records[len(other)].RecordId))
	assert.NoError(t, dns.DeleteRecord(fqdn, zone, "target"))
	assert.Equal(t, []string{"id-case-variant", "id-other-rr", "id-other-type", "id-other-value"}, recordIDs(client.records))
	assert.NoError(t, dns.DeleteRecord(fqdn, zone, "target"))
	assert.Equal(t, recordIDs(other), recordIDs(client.records))
}

func recordIDs(records []*alidns.DescribeDomainRecordsResponseBodyDomainRecordsRecord) []string {
	ids := make([]string, 0, len(records))
	for _, record := range records {
		ids = append(ids, tea.StringValue(record.RecordId))
	}
	return ids
}
