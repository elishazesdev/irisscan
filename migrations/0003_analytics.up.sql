CREATE TABLE IF NOT EXISTS pod_analytics (
    chain_id              integer     NOT NULL DEFAULT 1,
    pod                   text        NOT NULL CHECK (pod ~ '^0x[0-9a-f]{40}$'),

    collateral            numeric(78,0) NOT NULL DEFAULT 0,
    debt                  numeric(78,0) NOT NULL DEFAULT 0,
    bond                  numeric(78,0) NOT NULL DEFAULT 0,
    bond_requirement      numeric(78,0) NOT NULL DEFAULT 0,
    fixed_leg             numeric(78,0) NOT NULL DEFAULT 0,
    floating_leg          numeric(78,0) NOT NULL DEFAULT 0,
    surplus               numeric(78,0) NOT NULL DEFAULT 0,
    collateral_index      numeric(78,0) NOT NULL DEFAULT 0,
    debt_index            numeric(78,0) NOT NULL DEFAULT 0,
    last_update           bigint      NOT NULL DEFAULT 0,
    venue_id              smallint,
    venue_data            text,

    residual              numeric(78,0) NOT NULL DEFAULT 0,
    net                   numeric(78,0) NOT NULL DEFAULT 0,
    performance_fee       numeric(78,0) NOT NULL DEFAULT 0,
    surplus_fee           numeric(78,0) NOT NULL DEFAULT 0,
    claim_solver_debt     numeric(78,0) NOT NULL DEFAULT 0,
    claim_fee_debt        numeric(78,0) NOT NULL DEFAULT 0,
    claim_solver_collateral numeric(78,0) NOT NULL DEFAULT 0,
    claim_fee_collateral  numeric(78,0) NOT NULL DEFAULT 0,

    bond_healthy          boolean     NOT NULL DEFAULT true,

    state_block           bigint      NOT NULL DEFAULT 0,
    entry_count           integer     NOT NULL DEFAULT 0,
    updated_at            timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (chain_id, pod)
);

CREATE TABLE IF NOT EXISTS pod_entries (
    chain_id           integer      NOT NULL DEFAULT 1,
    pod                text         NOT NULL CHECK (pod ~ '^0x[0-9a-f]{40}$'),
    entry_id           integer      NOT NULL,
    block_number       bigint       NOT NULL,
    log_index          integer      NOT NULL,
    tx_hash            bytea        NOT NULL CHECK (octet_length(tx_hash) = 32),
    event_type         text         NOT NULL,
    ts                 timestamptz  NOT NULL,
    idempotency_key    text         NOT NULL,
    descr              text         NOT NULL DEFAULT '',
    reverses_entry_id  integer,
    lines              jsonb        NOT NULL,
    updated_at         timestamptz  NOT NULL DEFAULT now(),
    PRIMARY KEY (chain_id, pod, entry_id)
);

CREATE INDEX IF NOT EXISTS pod_entries_pod_block_idx
    ON pod_entries (chain_id, pod, block_number, log_index);
