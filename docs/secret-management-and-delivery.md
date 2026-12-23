#

## DEV: SOPS + age + Flux
```mermaid
flowchart TB
    subgraph DevPC["Локальна машина розробника"]
        direction LR
        PM["Password Manager\nAGE-SECRET-KEY"]:::key
        PUB[".sops.yaml\nпублічний age1..."]:::code
        ENC["sops --encrypt\nбез приватного ключа"]:::action
        PUB --> ENC
    end

    subgraph Git["GitHub (PerVenT/kbot)"]
        direction LR
        GITLEAKS["gitleaks Validation\npre-commit + PerVenT/secops CI"]:::sec
        SEC_ENC["kbot-secret.enc.yaml\nENC[AES256_GCM]"]:::code
        GITLEAKS --> SEC_ENC
    end

    subgraph Cluster["k3d dev кластер"]
        direction LR
        AGE_SEC["Secret flux-system/sops-age\nприватний ключ у RAM"]:::key
        KC["Flux kustomize-controller\ndecryption: sops"]:::flux
        K8S_SEC["Secret kbot/kbot\nplaintext у кластері"]:::secret
        POD["Pod kbot\nTELE_TOKEN"]:::pod
        AGE_SEC --> KC --> K8S_SEC --> POD
    end

    ENC -->|"git push (SSH-підпис)"| GITLEAKS
    PM -. "1 раз через pipe/stdin при dev-up" .-> AGE_SEC
    SEC_ENC -->|"Flux pull (RO deploy key)"| KC

    classDef key fill:#FEF9E7,stroke:#F4D03F,color:#1F2937
    classDef code fill:#F4F6F9,stroke:#CBD5E1,color:#1F2937
    classDef action fill:#EFF6FF,stroke:#93C5FD,color:#1E3A8A
    classDef sec fill:#ECFDF5,stroke:#6EE7B7,color:#065F46
    classDef flux fill:#EFF6FF,stroke:#60A5FA,color:#1E40AF
    classDef secret fill:#F5F3FF,stroke:#C4B5FD,color:#4C1D95
    classDef pod fill:#ECFDF5,stroke:#34D399,color:#065F46
    style DevPC fill:#FAFAFA,stroke:#CBD5E1,stroke-dasharray: 5 5
    style Git fill:#FAFAFA,stroke:#CBD5E1,stroke-dasharray: 5 5
    style Cluster fill:#F0FDF4,stroke:#86EFAC,stroke-dasharray: 5 5
```
## STAGE: SOPS + GCP KMS + Flux
```mermaid
flowchart TB
    subgraph DevPC["Локальна машина розробника"]
        direction LR
        GCLOUD["gcloud auth\nроль: cryptoKeyEncrypter"]:::key
        ENC["sops --encrypt --gcp-kms\nгенерує DEK"]:::action
        GCLOUD --> ENC
    end

    subgraph GCP["Google Cloud Platform"]
        direction LR
        KMS["Cloud KMS\nKeyRing sops / CryptoKey sops-key"]:::key
    end

    subgraph Git["GitHub (PerVenT/kbot)"]
        direction LR
        GITLEAKS["gitleaks Validation\npre-commit + PerVenT/secops CI"]:::sec
        SEC_ENC["kbot-secret.enc.yaml\ndata + зашифрований DEK"]:::code
        GITLEAKS --> SEC_ENC
    end

    subgraph Cluster["demo кластер (Hetzner k3s / GKE)"]
        direction LR
        SA["SA kustomize-controller\nGSA: тільки cryptoKeyDecrypter"]:::key
        KC["Flux kustomize-controller\ndecryption: sops"]:::flux
        K8S_SEC["Secret kbot/kbot\nplaintext у кластері"]:::secret
        POD["Pod kbot\nTELE_TOKEN"]:::pod
        SA --> KC --> K8S_SEC --> POD
    end

    ENC <-->|"Encrypt DEK"| KMS
    ENC -->|"git push (SSH-підпис)"| GITLEAKS
    SEC_ENC -->|"Flux pull (RO deploy key)"| KC
    KC <-->|"Decrypt DEK (WI або pipe-creds)"| KMS

    classDef key fill:#FEF9E7,stroke:#F4D03F,color:#1F2937
    classDef code fill:#F4F6F9,stroke:#CBD5E1,color:#1F2937
    classDef action fill:#EFF6FF,stroke:#93C5FD,color:#1E3A8A
    classDef sec fill:#ECFDF5,stroke:#6EE7B7,color:#065F46
    classDef flux fill:#EFF6FF,stroke:#60A5FA,color:#1E40AF
    classDef secret fill:#F5F3FF,stroke:#C4B5FD,color:#4C1D95
    classDef pod fill:#ECFDF5,stroke:#34D399,color:#065F46
    style DevPC fill:#FAFAFA,stroke:#CBD5E1,stroke-dasharray: 5 5
    style GCP fill:#FFFBEB,stroke:#FCD34D,stroke-dasharray: 5 5
    style Git fill:#FAFAFA,stroke:#CBD5E1,stroke-dasharray: 5 5
    style Cluster fill:#F0FDF4,stroke:#86EFAC,stroke-dasharray: 5 5
```
## PROD: GCP Secret Manager + External Secrets Operator
```mermaid
flowchart TB
    subgraph Admin["Оператор / Ротація секрету"]
        direction LR
        ROT["gcloud secrets versions add\nчерез pipe/stdin, без Git"]:::action
    end

    subgraph GCP["Google Cloud Platform"]
        direction LR
        SM["GCP Secret Manager\nkbot-tele-token (Free Tier $0)"]:::key
        IAM["GSA eso-reader\nтільки secretAccessor"]:::sec
        IAM -->|"Read latest version"| SM
    end

    subgraph Git["GitHub (PerVenT/kbot)"]
        direction LR
        GITLEAKS["gitleaks Validation\npre-commit + PerVenT/secops CI"]:::sec
        ES_YAML["ClusterSecretStore + ExternalSecret\nлише ім'я секрету"]:::code
        GITLEAKS --> ES_YAML
    end

    subgraph GKE["GKE prod кластер"]
        direction LR
        FLUX["Flux kustomize-controller"]:::flux
        ESO["External Secrets Operator\nGKE Workload Identity"]:::action
        K8S_SEC["Secret kbot/kbot\nrefreshInterval: 1h"]:::secret
        POD["Pod kbot\nTELE_TOKEN"]:::pod
        FLUX --> ESO --> K8S_SEC --> POD
    end

    ROT -->|"Нова версія токена"| SM
    ES_YAML -->|"Flux pull (RO deploy key)"| FLUX
    ESO <-->|"OIDC Workload Identity (0 JSON-ключів)"| IAM

    classDef key fill:#FEF9E7,stroke:#F4D03F,color:#1F2937
    classDef code fill:#F4F6F9,stroke:#CBD5E1,color:#1F2937
    classDef action fill:#EFF6FF,stroke:#93C5FD,color:#1E3A8A
    classDef sec fill:#ECFDF5,stroke:#6EE7B7,color:#065F46
    classDef flux fill:#EFF6FF,stroke:#60A5FA,color:#1E40AF
    classDef secret fill:#F5F3FF,stroke:#C4B5FD,color:#4C1D95
    classDef pod fill:#ECFDF5,stroke:#34D399,color:#065F46
    style Admin fill:#FAFAFA,stroke:#CBD5E1,stroke-dasharray: 5 5
    style GCP fill:#FFFBEB,stroke:#FCD34D,stroke-dasharray: 5 5
    style Git fill:#FAFAFA,stroke:#CBD5E1,stroke-dasharray: 5 5
    style GKE fill:#F0FDF4,stroke:#86EFAC,stroke-dasharray: 5 5
```