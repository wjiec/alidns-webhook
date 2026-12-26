// SPDX-License-Identifier: MIT

package main

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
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
	assert.Equal(f.t, "_acme-challenge", tea.StringValue(req.KeyWord))
	assert.Equal(f.t, "EXACT", tea.StringValue(req.SearchMode))
	body := new(alidns.DescribeDomainRecordsResponseBody)
	body.SetTotalCount(int64(len(f.records)))
	// Return one record per page, including unrelated results.
	i := *req.PageNumber - 1
	if i < *body.TotalCount {
		body.DomainRecords = new(alidns.DescribeDomainRecordsResponseBodyDomainRecords)
		body.DomainRecords.Record = f.records[i : i+1]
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
		new(record).SetRR(rr).SetType("TXT").SetValue("other").SetRecordId("1"),
		new(record).SetRR("different").SetType("TXT").SetValue("target").SetRecordId("2"),
		new(record).SetRR(rr).SetType("CNAME").SetValue("target").SetRecordId("3"),
	}
	client := &fakeRecords{t: t, records: append([]*record(nil), other...)}
	dns := &AliDNS{cli: client}
	assert.NoError(t, dns.AddRecord(fqdn, zone, "target"))
	assert.NoError(t, dns.AddRecord(fqdn, zone, "target"))
	assert.Len(t, client.records, len(other)+1)
	assert.NoError(t, dns.DeleteRecord(fqdn, zone, "target"))
	assert.Equal(t, other, client.records)
	assert.NoError(t, dns.DeleteRecord(fqdn, zone, "target"))
	assert.Equal(t, other, client.records)
}
