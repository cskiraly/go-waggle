# Pollinate

Pollinate is a protocol to broadcast PQ attestations over a single waggle topic. Informally, nodes
share the set of attestations they have, without forwarding the attestation data itself, with many peers. Peers then pull specific attestations they want. Relying on pulling attestations makes it more bandwidth efficient. 

## Protocol

### Sharing attestation sets
Every node maintains a set `S` of Announce Peers with whom it shares the set of attestations it has. To share
the set of attestations it uses the `available` field of `PollinateMetadata`. See [Wire Format](#wire-format). 

Every `MD_TICK` ms it shares its attestation set with `D_MD` peers. It picks peers in a earliest
informed first fashion such that over time every peer hears from the node. The node does not send
the set to a peer that has already received the current set from it. 

Every `SYNC_TICK` ms it sends a sync request to `D_SYNC` random peers in `S`. A sync
request has the `sync_me` boolean set to true and no other metadata. Its `objectID` is
`SYNC_OBJECT_ID`. This request helps it catch up if it has too few peers sharing their `available`
metadata. 


### Requesting Attestations
On receiving a message with `available` metadata from a peer, the node does the following: 
- It updates the set of attestations available with the peer. 
- It checks if the peer has any attestations that it doesn't and has no outstanding requests for. 
  If there are such attestations it requests the attestations from the peer, and adds the 
  attestations to the set of outstanding requests.  

An outstanding request expires `REQUEST_TIMEOUT` ms after the node sent it. If there are other
peers that have the same attestation, the node then requests the attestation from a different peer. 

On receiving a message with `sync_me` set to true, the node sends its `available` set for each
object that it has to the requesting peer. 


### Sending attestations
- If the peer has requested any attestations with `requests` metadata, it queues up the attestations
  for delivery to the peer. 
- The node sends at most 2 attestations in one message. It keeps at most 2 messages in the waggle
  send queue of a peer. Thus the node can drop a queued attestation if the peer gets it from a
  different peer.
- On receiving an attestation, if a node sees that none of its peers other than the sender have the 
  attestation, it forwards it to `D_FORWARD` peers without waiting for a request. 


### Publishing attestations
If the node is publishing attestations it picks `D_PUBLISH` peers and sends its attestations to
them.  


## Wire Format

Pollinate uses one waggle topic for each attestation subnet. The fields of the waggle `ObjectPieces`
message contain SSZ objects.

### `objectID`

The object is the set of attestations of one committee for one `AttestationData`.

```python
class PollinateObjectID(Container):
    committee_index: CommitteeIndex
    data: AttestationData
```

The committee of the object is:

```python
committee = get_beacon_committee(state, data.slot, committee_index)
```

A sync request does not refer to an object. Its `objectID` is the 4 bytes `SYNC_OBJECT_ID` (`0xDF80AD52`).

### `piecesMetadata`

```python
class PollinateMetadata(Container):
    # Bit i is set if the node has the attestation of committee[i].
    # The length is len(committee), or 0 if the field is not used.
    available: Bitlist[MAX_VALIDATORS_PER_COMMITTEE]
    # Committee positions of the attestations that the node requests.
    requests: List[uint16, MAX_VALIDATORS_PER_COMMITTEE]
    sync_me: boolean
```

### `pieces`

`pieces` is a `List[PollinatePiece, MAX_VALIDATORS_PER_COMMITTEE]`.

```python
class PollinatePiece(Container):
    attester_index: ValidatorIndex
    signature: XMSSSignature
```

A piece and the `objectID` together give one `SingleAttestation`.


## Recommended Parameters
`S` = 20 
`MD_TICK` = 50ms
`D_MD` = 10

`SYNC_TICK` = 500ms
`D_SYNC` = 1

`REQUEST_TIMEOUT` = 500ms

`D_FORWARD` = 1

`D_PUBLISH` = 8

The metadata sync parameters are set such that the node spends about 80KB of metadata every second.
This is small enough even for home nodes. 
