CREATE TABLE IF NOT EXISTS pod_health (
    chain_id            integer     NOT NULL DEFAULT 1,
    pod                 text        NOT NULL CHECK (pod ~ '^0x[0-9a-f]{40}$'),
    block_number        bigint      NOT NULL,
    snapshot_at         timestamptz NOT NULL DEFAULT now(),
    collateral          numeric(78,0),
    debt                numeric(78,0),
    bond                numeric(78,0),
    bond_requirement    numeric(78,0),
    fixed_leg           numeric(78,0),
    floating_leg        numeric(78,0),
    surplus             numeric(78,0),
    collateral_index    numeric(78,0),
    debt_index          numeric(78,0),
    bond_health_factor  numeric(30,10),
    liquidatable_at     bigint,
    venue_liquidated    boolean,
    candidate           boolean     NOT NULL DEFAULT false,
    candidate_reasons   text[],
    bond_drawdown       numeric(78,0),
    bond_hf             numeric(30,10),
    PRIMARY KEY (chain_id, pod, snapshot_at)
);

CREATE INDEX IF NOT EXISTS pod_health_candidate_idx ON pod_health (chain_id, candidate, snapshot_at DESC);
CREATE INDEX IF NOT EXISTS pod_health_pod_idx ON pod_health (chain_id, pod, snapshot_at DESC);
