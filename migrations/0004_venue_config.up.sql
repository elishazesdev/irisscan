CREATE TABLE IF NOT EXISTS venue_state_latest (
    chain_id                integer     NOT NULL DEFAULT 1,
    pod                     text        NOT NULL CHECK (pod ~ '^0x[0-9a-f]{40}$'),
    block_number            bigint      NOT NULL,
    block_ts                bigint      NOT NULL,

    venue_id                smallint    NOT NULL,
    adapter                 text        NOT NULL,

    lltv                    numeric(78,0),
    lltv_source             text        CHECK (lltv_source IN ('adapter_call','market_data')),
    lltv_mismatch           boolean     NOT NULL DEFAULT false,

    price                   numeric(78,0),
    price_scale             numeric(78,0),

    venue_debt              numeric(78,0),
    venue_collateral        numeric(78,0),
    collateral_index        numeric(78,0),
    debt_index              numeric(78,0),
    venue_hf                numeric(78,0),
    venue_liquidation_price numeric(78,0),
    iris_hf                 numeric(78,0),

    borrow_apy              numeric(78,0),
    utilization             numeric(78,0),
    formula_version         text        NOT NULL DEFAULT '1',
    updated_at              timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chain_id, pod)
);

CREATE INDEX IF NOT EXISTS venue_state_latest_block_idx
    ON venue_state_latest (chain_id, block_number);

CREATE TABLE IF NOT EXISTS market_registry (
    chain_id            integer     NOT NULL DEFAULT 1,
    data_hash           text        NOT NULL CHECK (data_hash ~ '^0x[0-9a-f]{64}$'),
    venue_id            smallint    NOT NULL,

    loan_token          text,
    collateral_token    text,
    oracle              text,
    irm                 text,
    lltv                numeric(78,0),

    enabled             boolean,
    enabled_checked_at  bigint,
    first_seen_block    bigint      NOT NULL,
    updated_at          timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chain_id, data_hash)
);

CREATE INDEX IF NOT EXISTS market_registry_venue_idx
    ON market_registry (chain_id, venue_id);

CREATE TABLE IF NOT EXISTS config_events (
    chain_id        integer     NOT NULL DEFAULT 1,
    block_number    bigint      NOT NULL,
    log_index       integer     NOT NULL,
    block_ts        bigint      NOT NULL,
    tx_hash         bytea       NOT NULL CHECK (octet_length(tx_hash) = 32),
    kind            text        NOT NULL,
    payload         jsonb       NOT NULL,
    topic0          text        NOT NULL,
    PRIMARY KEY (chain_id, block_number, log_index)
);

CREATE INDEX IF NOT EXISTS config_events_kind_idx
    ON config_events (chain_id, kind, block_number DESC);

CREATE TABLE IF NOT EXISTS fee_eras (
    chain_id                integer     NOT NULL DEFAULT 1,
    effective_from_block    bigint      NOT NULL,
    effective_from_log_index integer    NOT NULL,
    fee_bp                  integer     NOT NULL CHECK (fee_bp >= 0),
    PRIMARY KEY (chain_id, effective_from_block, effective_from_log_index)
);

CREATE INDEX IF NOT EXISTS fee_eras_order_idx
    ON fee_eras (chain_id, effective_from_block DESC, effective_from_log_index DESC);

CREATE TABLE IF NOT EXISTS unrouted_events (
    chain_id        integer     NOT NULL DEFAULT 1,
    block_number    bigint      NOT NULL,
    log_index       integer     NOT NULL,
    topic0          text        NOT NULL,
    raw             jsonb       NOT NULL,
    seen_at         timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chain_id, block_number, log_index)
);

CREATE INDEX IF NOT EXISTS unrouted_events_topic_idx
    ON unrouted_events (chain_id, topic0);

CREATE TABLE IF NOT EXISTS blms (
    chain_id           integer NOT NULL DEFAULT 1,
    blm                text    NOT NULL CHECK (blm ~ '^0x[0-9a-f]{40}$'),
    enabled_from_block bigint  NOT NULL,
    PRIMARY KEY (chain_id, blm)
);

CREATE TABLE IF NOT EXISTS bond_lltvs (
    chain_id           integer     NOT NULL DEFAULT 1,
    lltv               numeric(78,0) NOT NULL,
    enabled_from_block bigint      NOT NULL,
    PRIMARY KEY (chain_id, lltv)
);

ALTER TABLE venue_adapters ALTER COLUMN name DROP NOT NULL;

ALTER TABLE pods ADD COLUMN IF NOT EXISTS fee_source text
    CHECK (fee_source IN ('event','subgraph'));

COMMENT ON COLUMN pods.fee IS
    'Protocol fee snapshotted at take (WAD 1e18). Source: fee_eras (SetFee timeline) or the subgraph fallback — see fee_source.';

ALTER TABLE pod_health ADD COLUMN IF NOT EXISTS bond_drawdown numeric(78,0);
ALTER TABLE pod_health ADD COLUMN IF NOT EXISTS bond_hf numeric(30,10);

COMMENT ON COLUMN pods.bond_requirement IS
    'event-sourced, structurally 0; do not serve — no event carries bondRequirement. Use pod_health/pod_analytics instead.';
