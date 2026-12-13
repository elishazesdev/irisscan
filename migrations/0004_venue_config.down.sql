ALTER TABLE pod_health DROP COLUMN IF EXISTS bond_hf;
ALTER TABLE pod_health DROP COLUMN IF EXISTS bond_drawdown;
ALTER TABLE pods DROP COLUMN IF EXISTS fee_source;

DROP TABLE IF EXISTS unrouted_events;
DROP TABLE IF EXISTS fee_eras;
DROP TABLE IF EXISTS bond_lltvs;
DROP TABLE IF EXISTS blms;
DROP TABLE IF EXISTS config_events;
DROP TABLE IF EXISTS market_registry;
DROP TABLE IF EXISTS venue_state_latest;
