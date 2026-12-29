Alidns-Webhook
---

[![Go Report Card](https://goreportcard.com/badge/github.com/wjiec/alidns-webhook)](https://goreportcard.com/report/github.com/wjiec/alidns-webhook)
[![GitHub license](https://img.shields.io/github/license/wjiec/alidns-webhook.svg)](https://github.com/wjiec/alidns-webhook/blob/main/LICENSE)
[![Kubernetes Compatible](https://github.com/wjiec/alidns-webhook/actions/workflows/k8s-compatible.yml/badge.svg)](https://github.com/wjiec/alidns-webhook/actions/workflows/k8s-compatible.yml)

## Overview

alidns-webhook is a generic ACME solver for [cert-manager](https://github.com/cert-manager/cert-manager).

### Quick start

The solver needs `alidns:DescribeDomainRecords`, `alidns:AddDomainRecord` and
`alidns:DeleteDomainRecord` for challenge records.

**Upgrading to v1.1.0?** If you use a custom RAM policy, grant
`alidns:DeleteDomainRecord` before upgrading. The solver now removes only
the TXT value for the current challenge and no longer uses
`UpdateDomainRecord` or `DeleteSubDomainRecords`.

#### Install webhook

Install [cert-manager][1] first. Choose one of the two Helm commands below.
Replace `acme.yourcompany.com` with the group name you will use in your issuer.

##### Helm repository

```bash
helm upgrade --install alidns-webhook alidns-webhook \
    --repo https://wjiec.github.io/alidns-webhook \
    --namespace cert-manager --create-namespace \
    --set groupName=acme.yourcompany.com
```

##### OCI registry (GitHub Container Registry)

```bash
helm upgrade --install alidns-webhook oci://ghcr.io/wjiec/charts/alidns-webhook \
    --namespace cert-manager --create-namespace \
    --set groupName=acme.yourcompany.com
```

To install v1.1.0, add `--version 1.1.0` to either command.
If you installed cert-manager using the Bitnami chart, also add
`--set certManager.serviceAccountName=cert-manager-controller`.

##### Aliyun image registry

If you can't get the image directly through DockerHub, you can use Aliyun's image repository
by adding the following parameter to the installation command:
```plain
--set image.repository=registry.cn-hangzhou.aliyuncs.com/wjiec/alidns-webhook
```


#### Configure an issuer

Create this definition locally and update the email address and groupName to your own. Please see more details in [cert-manager configuration][2].

__Ensure the `groupName` matches the config in the webhook.__

```yaml
#
# example-acme-issuer.yaml
#

apiVersion: v1
kind: Secret
metadata:
  name: alidns-secret
  namespace: cert-manager
stringData:
  access-key-id: "Your Access Key Id"
  access-key-secret: "Your Access Key Secret"
---
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: example-acme
spec:
  acme:
    # The ACME server URL
    server: https://acme-v02.api.letsencrypt.org/directory
    # Email address used for ACME registration
    email: your@example.com # Change ME
    # Name of a secret used to store the ACME account private key
    privateKeySecretRef:
      name: example-acme
    solvers:
      - dns01:
          webhook:
            groupName: acme.yourcompany.com # Change ME
            solverName: alidns
            config:
              region: "cn-hangzhou" # Optional
              accessKeyIdRef:
                name: alidns-secret
                key: access-key-id
              accessKeySecretRef:
                name: alidns-secret
                key: access-key-secret
```

Once edited, apply the custom resource:
```bash
kubectl create --edit -f example-acme-issuer.yaml
```


#### Creating Certificate or deploy a TLS Ingress

We can deploy a certificate directly on Ingress, edit the ingress add the annotations:
```yaml
kind: Ingress
apiVersion: networking.k8s.io/v1
metadata:
  name: foo-example-com
  annotations:
    cert-manager.io/cluster-issuer: "example-acme"
    # cert-manager.io/issuer: "example-acme"
spec:
  tls:
  - hosts:
    - foo.example.com
    secretName: foo-example-com-tls
  rules:
  - host: foo.example.com
    http:
      paths:
      - path: /
        pathType: Prefix
        backend:
          service:
            name: backend-service
            port:
              name: http
```

Or we can create a Certificate resource that is to be honored by an issuer which is to be kept up-to-date.
```yaml
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: star-example-com
spec:
  secretName: star-example-com-tls
  commonName: "example.com"
  dnsNames:
  - "example.com"
  - "*.example.com"
  issuerRef:
    name: example-acme
    kind: ClusterIssuer
    # kind: Issuer
```
Then we can refer to that secrets(`secretName`) in Ingress.


### Kubernetes compatibility

| alidns-webhook | Helm chart  | Kubernetes |
|----------------|-------------|------------|
| v1.1.0         | 1.1.0       | 1.34–1.37  |
| v1.0.3         | 1.0.3       | 1.31–1.35  |
| v1.0.0–v1.0.2  | 1.0.0–1.0.2 | 1.26–1.31  |
| v0.1.0         | 0.1.0       | 1.26–1.31  |

## License

[MIT License](https://github.com/wjiec/alidns-webhook/blob/main/LICENSE)


[1]: https://cert-manager.io/docs/installation/
[2]: https://cert-manager.io/docs/configuration/
