# PQ message size per topic (`consensus-specs` `pq@241e84f19`)

| Topic | Message type | Size | Note |
|---|---|---|---|
| `attestation_{subnet_id}` | `SingleAttestation` | 2,509 B | |
| `head_vote` | `HeadVoteMessage` | 3,477 B | |
| `payload_attestation_message` | `PayloadAttestationMessage` | 2,454 B | |
| `attestation_aggregate` | `SignedAggregateAndProof` | 303,018 B | Topic is TODO in spec. `pq` shape, 300 KB proof |
| `beacon_block` | `SignedBeaconBlock` | 311,593–316,901 B | One 300 KB proof, 21 blobs, no head votes |
| `execution_payload` | `SignedExecutionPayloadEnvelope` | 500,000 B | Assumption |
| `execution_payload_bid` | `SignedExecutionPayloadBid` | 3,640 B | 21 blobs |
| `proposer_preferences` | `SignedProposerPreferences` | 2,480 B | |
| `data_column_sidecar_{subnet_id}` | `DataColumnSidecar` | 44,072 B | 21 blobs |
| `proposer_slashing` | `ProposerSlashing` | 5,032 B | |
| `attester_slashing` | `AttesterSlashing` | 631,466 B | One committee and one proof per attestation. Cap 4,194,506 B |
