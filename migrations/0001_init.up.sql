CREATE TABLE IF NOT EXISTS sync_cursor (
    chain_id        integer     PRIMARY KEY DEFAULT 1,
    last_block      bigint      NOT NULL,
    last_block_hash bytea       NOT NULL CHECK (octet_length(last_block_hash) = 32),
    updated_at      timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS protocol_contracts (
    chain_id     integer NOT NULL DEFAULT 1,
    name         text    NOT NULL,
    address      text    NOT NULL CHECK (address ~ '^0x[0-9a-f]{40}$'),
    version      text,
    deploy_block bigint  NOT NULL,
    enabled      boolean NOT NULL DEFAULT true,
    PRIMARY KEY (chain_id, name)
);

CREATE TABLE IF NOT EXISTS pods (
    chain_id         integer NOT NULL DEFAULT 1,
    pod              text    NOT NULL CHECK (pod ~ '^0x[0-9a-f]{40}$'),

    borrower         text    NOT NULL,
    solver           text    NOT NULL,
    collateral_token text    NOT NULL,
    debt_token       text    NOT NULL,
    maturity         bigint  NOT NULL,
    duration         integer NOT NULL,
    overdue_period   integer NOT NULL,
    fixed_rate       numeric(78,0) NOT NULL,
    overdue_rate     numeric(78,0) NOT NULL,
    bond_lltv        numeric(78,0) NOT NULL,
    fee              numeric(78,0) NOT NULL,
    venue_bitmap     numeric(78,0) NOT NULL,
    opened_block     bigint  NOT NULL,
    opened_log_index integer NOT NULL,
    opened_tx        bytea   NOT NULL CHECK (octet_length(opened_tx) = 32),

    status           text    NOT NULL DEFAULT 'active'
                     CHECK (status IN ('active','overdue','liquidatable','resolved')),
    collateral       numeric(78,0) NOT NULL DEFAULT 0,
    debt             numeric(78,0) NOT NULL DEFAULT 0,
    bond             numeric(78,0) NOT NULL DEFAULT 0,
    bond_requirement numeric(78,0) NOT NULL DEFAULT 0,
    fixed_leg        numeric(78,0) NOT NULL DEFAULT 0,
    floating_leg     numeric(78,0) NOT NULL DEFAULT 0,
    surplus          numeric(78,0) NOT NULL DEFAULT 0,
    collateral_index numeric(78,0) NOT NULL DEFAULT 0,
    debt_index       numeric(78,0) NOT NULL DEFAULT 0,
    venue_id         smallint,
    venue_data       text,
    last_update      bigint  NOT NULL DEFAULT 0,
    state_block      bigint  NOT NULL DEFAULT 0,
    updated_at       timestamptz NOT NULL DEFAULT now(),

    PRIMARY KEY (chain_id, pod)
);
CREATE INDEX IF NOT EXISTS pods_status_idx   ON pods (chain_id, status);
CREATE INDEX IF NOT EXISTS pods_borrower_idx ON pods (chain_id, borrower);
CREATE INDEX IF NOT EXISTS pods_solver_idx   ON pods (chain_id, solver);

CREATE TABLE IF NOT EXISTS position_events (
    chain_id         integer NOT NULL DEFAULT 1,
    block_number     bigint  NOT NULL,
    log_index        integer NOT NULL,
    block_hash       bytea   NOT NULL,
    tx_hash          bytea   NOT NULL,
    emitter          text    NOT NULL,
    pod              text    NOT NULL,
    kind             text    NOT NULL,
    timestamp        bigint  NOT NULL,
    collateral       numeric(78,0),
    debt             numeric(78,0),
    bond             numeric(78,0),
    bond_requirement numeric(78,0),
    collateral_index numeric(78,0),
    debt_index       numeric(78,0),
    fixed_leg        numeric(78,0),
    floating_leg     numeric(78,0),
    surplus          numeric(78,0),
    venue_id         smallint,
    data             text,
    payload          jsonb,
    PRIMARY KEY (chain_id, block_number, log_index)
);
CREATE INDEX IF NOT EXISTS position_events_pod_idx  ON position_events (chain_id, pod, block_number, log_index);
CREATE INDEX IF NOT EXISTS position_events_kind_idx ON position_events (chain_id, kind, block_number DESC);
CREATE INDEX IF NOT EXISTS position_events_block_idx ON position_events (chain_id, block_number DESC);

CREATE TABLE IF NOT EXISTS venue_adapters (
    chain_id integer NOT NULL DEFAULT 1,
    venue_id smallint NOT NULL,                  -- 0 = Aave V3, 1 = Morpho, 2 = SparkLend
    adapter  text NOT NULL CHECK (adapter ~ '^0x[0-9a-f]{40}$'),
    name     text NOT NULL,
    enabled  boolean NOT NULL DEFAULT true,
    PRIMARY KEY (chain_id, venue_id)
);

CREATE TABLE IF NOT EXISTS blm_params (
    chain_id     integer NOT NULL DEFAULT 1,
    debt_token   text    NOT NULL,
    blm          text    NOT NULL,
    slope        numeric(78,0) NOT NULL,
    intercept    numeric(78,0) NOT NULL,
    updated_block bigint NOT NULL DEFAULT 0,
    PRIMARY KEY (chain_id, debt_token, blm)
);

CREATE TABLE IF NOT EXISTS tokens (
    chain_id  integer NOT NULL DEFAULT 1,
    address   text    NOT NULL CHECK (address ~ '^0x[0-9a-f]{40}$'),
    symbol    text    NOT NULL,
    name      text,
    decimals  smallint NOT NULL,
    price_usd numeric(20,8),
    price_at  timestamptz,
    PRIMARY KEY (chain_id, address)
);

CREATE TABLE IF NOT EXISTS provider_stats (
    provider   text    NOT NULL,
    kind       text    NOT NULL,                 -- graphql | rpc
    ok         boolean NOT NULL,
    latency_ms integer,
    error      text,
    seen_at    timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS provider_stats_seen_idx ON provider_stats (provider, seen_at DESC);
