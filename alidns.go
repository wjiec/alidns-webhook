// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"strings"

	alidns "github.com/alibabacloud-go/alidns-20150109/v4/client"
	openapi "github.com/alibabacloud-go/darabonba-openapi/v2/client"
	"github.com/alibabacloud-go/tea/tea"
	acme "github.com/cert-manager/cert-manager/pkg/acme/webhook/apis/acme/v1alpha1"
	cmmeta "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	"github.com/cert-manager/cert-manager/pkg/issuer/acme/dns/util"
	"github.com/pkg/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"
)

const (
	DNSRecordType     = "TXT"
	CombinationSearch = "COMBINATION"
)

// AliSolver implements the provider-specific logic needed to
// 'present' an ACME challenge TXT record for your own DNS provider.
type AliSolver struct {
	ctx  context.Context
	kube *kubernetes.Clientset
}

// Name is used as the name for this DNS solver when referencing it on the ACME
// Issuer resource.
//
// This should be unique **within the group name**, i.e. you can have two
// solvers configured with the same Name() **so long as they do not co-exist
// within a single webhook deployment**.
func (s *AliSolver) Name() string {
	return "alidns"
}

// Present is responsible for actually presenting the DNS record with the
// DNS provider.
//
// This method should tolerate being called multiple times with the same value.
// cert-manager itself will later perform a self check to ensure that the
// solver has correctly configured the DNS provider.
func (s *AliSolver) Present(challenge *acme.ChallengeRequest) error {
	klog.Infof("Presenting TXT record: %v", challenge.ResolvedFQDN)
	dns, err := s.loadAliDNS(challenge)
	if err != nil {
		klog.Errorf("Failed to load alidns caused by %q", err)
		return err
	}

	fqdn, zone := s.resolveChallengeDNSNames(s.ctx, challenge)
	if err = dns.AddRecord(fqdn, zone, challenge.Key); err != nil {
		klog.Errorf("Failed to add TXT record for %q caused by %q",
			challenge.ResolvedFQDN, err.Error())
	}

	return err
}

// CleanUp should delete the relevant TXT record from the DNS provider console.
//
// If multiple TXT records exist with the same record name (e.g.
// _acme-challenge.example.com) then **only** the record with the same `key`
// value provided on the ChallengeRequest should be cleaned up.
//
// This is in order to facilitate multiple DNS validations for the same domain
// concurrently.
func (s *AliSolver) CleanUp(challenge *acme.ChallengeRequest) error {
	klog.Infof("cleaning up TXT record: %v", challenge.ResolvedFQDN)
	dns, err := s.loadAliDNS(challenge)
	if err != nil {
		return err
	}

	fqdn, zone := s.resolveChallengeDNSNames(s.ctx, challenge)
	if err = dns.DeleteRecord(fqdn, zone, challenge.Key); err != nil {
		klog.Errorf("Failed to delete TXT record for %q caused by %q",
			challenge.ResolvedFQDN, err.Error())
	}

	return err
}

// Initialize will be called when the webhook first starts.
// This method can be used to instantiate the webhook, i.e. initialising
// connections or warming up caches.
// Typically, the kubeClientConfig parameter is used to build a Kubernetes
// client that can be used to fetch resources from the Kubernetes API, e.g.
// Secret resources containing credentials used to authenticate with DNS
// provider accounts.
// The stopCh can be used to handle early termination of the webhook, in cases
// where a SIGTERM or similar signal is sent to the webhook process.
func (s *AliSolver) Initialize(kubeClientConfig *rest.Config, stopCh <-chan struct{}) (err error) {
	s.kube, err = kubernetes.NewForConfig(kubeClientConfig)

	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-stopCh; cancel() }()
	s.ctx = ctx

	return
}

// loadAliDNS creates an AliDNS and used to solve a challenge with an ACME server.
func (s *AliSolver) loadAliDNS(challenge *acme.ChallengeRequest) (*AliDNS, error) {
	cfg, err := loadConfig(challenge.Config)
	if err != nil {
		return nil, err
	}

	accessKeyId, err := s.loadSecretData(cfg.AccessKeyIdRef, challenge.ResourceNamespace)
	if err != nil {
		return nil, err
	}
	if trimmed := bytes.TrimSpace(accessKeyId); len(trimmed) != len(accessKeyId) {
		klog.Warningf("There are blank characters in accessKeyId that have been trimmed")
		accessKeyId = trimmed
	}
	if !s.validSecretData(accessKeyId) {
		return nil, errors.New("The accessKeyId contains invalid characters")
	}

	accessKeySecret, err := s.loadSecretData(cfg.AccessKeySecretRef, challenge.ResourceNamespace)
	if err != nil {
		return nil, err
	}
	if trimmed := bytes.TrimSpace(accessKeySecret); len(trimmed) != len(accessKeySecret) {
		klog.Warningf("There are blank characters in accessKeySecret that have been trimmed")
		accessKeySecret = trimmed
	}
	if !s.validSecretData(accessKeySecret) {
		return nil, errors.New("The accessKeySecret contains invalid characters")
	}

	var endpoint = "dns.aliyuncs.com"
	if len(cfg.Region) != 0 {
		endpoint = "alidns." + cfg.Region + ".aliyuncs.com"
	}

	cli, err := alidns.NewClient(&openapi.Config{
		Endpoint:        &endpoint,
		AccessKeyId:     tea.String(string(accessKeyId)),
		AccessKeySecret: tea.String(string(accessKeySecret)),
	})
	if err != nil {
		return nil, err
	}

	return &AliDNS{cli: cli}, nil
}

// loadSecretData loads the specified secret from kubernetes resources.
func (s *AliSolver) loadSecretData(selector cmmeta.SecretKeySelector, ns string) ([]byte, error) {
	secret, err := s.kube.CoreV1().Secrets(ns).Get(s.ctx, selector.Name, metav1.GetOptions{})
	if err != nil {
		return nil, errors.Wrapf(err, "failed reading secret %q", ns+"/"+selector.Name)
	}

	if data, ok := secret.Data[selector.Key]; ok {
		return data, nil
	}
	return nil, errors.Errorf("couldn't find key %q in secret %q", selector.Key, ns+"/"+selector.Name)
}

// validSecretData reports whether data contains a control byte.
func (s *AliSolver) validSecretData(data []byte) bool {
	for _, b := range data {
		if b <= ' ' || b == 0x7f {
			return false
		}
	}
	return true
}

// resolveChallengeDNSNames returns the FQDN and the zone encompassing the challenge.
func (s *AliSolver) resolveChallengeDNSNames(ctx context.Context, challenge *acme.ChallengeRequest) (string, string) {
	fqdn, zone := challenge.ResolvedFQDN, challenge.ResolvedZone
	// A valid zone must itself contain at least two DNS labels.
	if !strings.Contains(strings.TrimRight(zone, "."), ".") {
		klog.Warningf("The zone %q is not a valid of FQDN %q, resolving via AliDNS", zone, fqdn)
		resolvedZone, err := resolveZone(ctx, fqdn, alidnsServers, true)
		if err != nil {
			klog.Errorf("Failed to resolve zone for %q via AliDNS: %s", fqdn, err)
			return fqdn, zone // keep original so the API call fails with a clear error
		}

		klog.Infof("Resolved zone %q for FQDN %q", resolvedZone, fqdn)
		zone = resolvedZone
	}

	return fqdn, zone
}

type recordClient interface {
	DescribeDomainRecords(*alidns.DescribeDomainRecordsRequest) (*alidns.DescribeDomainRecordsResponse, error)
	AddDomainRecord(*alidns.AddDomainRecordRequest) (*alidns.AddDomainRecordResponse, error)
	DeleteDomainRecord(*alidns.DeleteDomainRecordRequest) (*alidns.DeleteDomainRecordResponse, error)
}

// AliDNS manages DNS challenge records.
type AliDNS struct {
	cli recordClient
}

// challengeID looks up a single challenge. Other challenges can share the RR.
func (dns *AliDNS) findTXTRecordID(zone, rr, value string) (string, error) {
	req := new(alidns.DescribeDomainRecordsRequest)
	req.SetDomainName(util.UnFqdn(zone))
	// COMBINATION narrows the server response to this RR, type, and value.
	// AliDNS value matching is case-insensitive, so keep the exact local check
	// and pagination to avoid selecting a case variant from an earlier page.
	req.SetSearchMode(CombinationSearch)
	req.SetRRKeyWord(rr)
	req.SetType(DNSRecordType)
	req.SetValueKeyWord(value)

	var seen int64
	for page := int64(1); ; page++ {
		req.SetPageNumber(page)
		resp, err := dns.cli.DescribeDomainRecords(req)
		if err != nil {
			return "", err
		}
		if resp == nil || resp.Body == nil || resp.Body.TotalCount == nil || *resp.Body.TotalCount < 0 {
			return "", errors.New("invalid record count from aliyun")
		}
		if *resp.Body.TotalCount == 0 {
			return "", nil
		}
		if resp.Body.DomainRecords == nil || len(resp.Body.DomainRecords.Record) == 0 {
			return "", errors.New("missing record page from aliyun")
		}
		for _, record := range resp.Body.DomainRecords.Record {
			if record == nil || record.RR == nil || record.Type == nil || record.Value == nil {
				return "", errors.New("incomplete record from aliyun")
			}
			if strings.EqualFold(*record.RR, rr) && *record.Type == DNSRecordType && *record.Value == value {
				if tea.StringValue(record.RecordId) == "" {
					return "", errors.New("missing record ID from aliyun")
				}
				return *record.RecordId, nil
			}
		}
		seen += int64(len(resp.Body.DomainRecords.Record))
		if seen >= *resp.Body.TotalCount {
			return "", nil
		}
	}
}

// AddRecord presents a new challenge unless its value already exists.
func (dns *AliDNS) AddRecord(fqdn, zone, value string) error {
	rr, err := parseRR(fqdn, zone)
	if err != nil {
		return err
	}
	id, err := dns.findTXTRecordID(zone, rr, value)
	if err != nil || id != "" {
		return err
	}

	req := new(alidns.AddDomainRecordRequest)
	req.SetType(DNSRecordType)
	req.SetDomainName(util.UnFqdn(zone))
	req.SetRR(rr)
	req.SetValue(value)
	_, err = dns.cli.AddDomainRecord(req)
	return err
}

// DeleteRecord removes only the matching challenge, if present.
func (dns *AliDNS) DeleteRecord(fqdn, zone, value string) error {
	rr, err := parseRR(fqdn, zone)
	if err != nil {
		return err
	}
	id, err := dns.findTXTRecordID(zone, rr, value)
	if err != nil || id == "" {
		return err
	}

	req := new(alidns.DeleteDomainRecordRequest)
	req.SetRecordId(id)
	_, err = dns.cli.DeleteDomainRecord(req)
	return err
}

func parseRR(fqdn, zone string) (string, error) {
	suffix := "." + zone
	if !strings.HasSuffix(fqdn, suffix) {
		return "", errors.Errorf("invalid FQDN %q, zone = %q", fqdn, zone)
	}
	return strings.TrimSuffix(fqdn, suffix), nil
}
