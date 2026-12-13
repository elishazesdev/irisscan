#!/usr/bin/env python3
"""Export the reference dataset behind the V2 invariants.

Produces reference_chain1.json: the 20 pods of chain 1 (status + every guard
member) and the trial balance of the ledger. The invariant tests replay this
file, so it is a golden input: regenerate it ONLY when the reference dataset
itself changed, and show the diff.

The trial balance is the POST-V6 ledger (the fee-recipient share on 2150).
That is what the indexer writes once it has replayed the history with the
block-aware FeeRecipientAt — until then pod_entries still holds the pre-V6
2120 split and the script says so on stderr instead of silently exporting a
baseline the tests will reject.

    python3 export_reference.py > reference_chain1.json

Requires psql access to the indexer database (PSQL / PSQL_DB override the
defaults).
"""
import json
import os
import subprocess
import sys

DSN = ["-U", os.environ.get("PSQL", "iris_test"), "-d", os.environ.get("PSQL_DB", "iris_db")]

PODS_SQL = """
SELECT json_agg(json_build_object(
  'pod', pod,
  'status', status,
  'collateral', collateral::text,
  'debt', debt::text,
  'bond', bond::text,
  'bondRequirement', bond_requirement::text,
  'fixedLeg', fixed_leg::text,
  'surplus', surplus::text,
  'maturity', maturity,
  'overduePeriod', overdue_period,
  'lastUpdate', last_update,
  'collateralToken', collateral_token,
  'debtToken', debt_token
) ORDER BY pod)
FROM pods WHERE chain_id = 1;
"""

BALANCE_SQL = """
WITH l AS (
  SELECT (e->>'account') AS account,
         (e->>'asset')   AS asset,
         CASE WHEN (e->>'is_debit')::bool
              THEN  (e->>'amount')::numeric
              ELSE -(e->>'amount')::numeric END AS amt
  FROM pod_entries, jsonb_array_elements(lines) e
  WHERE chain_id = 1
)
SELECT json_agg(json_build_object(
  'account', account, 'asset', asset, 'balance', balance
) ORDER BY account, asset)
FROM (SELECT account, asset, sum(amt)::text AS balance FROM l
      GROUP BY account, asset) s;
"""

META_SQL = """
SELECT json_build_object(
  'chainId', 1,
  'podCount', (SELECT count(*) FROM pods WHERE chain_id = 1),
  'eventCount', (SELECT count(*) FROM position_events WHERE chain_id = 1),
  'headBlock', (SELECT coalesce(max(block_number), 0) FROM pod_health WHERE chain_id = 1),
  'eventKinds', (SELECT coalesce(json_object_agg(kind, n), '{}'::json)
                 FROM (SELECT kind, count(*) AS n FROM position_events
                       WHERE chain_id = 1 GROUP BY kind) s)
)::text;
"""


def q(sql):
    out = subprocess.run(["psql"] + DSN + ["-t", "-A", "-c", sql],
                         check=True, capture_output=True, text=True)
    return out.stdout.strip()


def main():
    meta = json.loads(q(META_SQL))
    pods = json.loads(q(PODS_SQL))
    balance = json.loads(q(BALANCE_SQL))
    if not pods:
        raise SystemExit("no pods for chain 1")

    # V6 guard: the pool must already be split. A pre-V6 pod_entries means the
    # indexer has not replayed yet — exporting it would silently revert the
    # baseline the tests pin.
    pool_usdc = next((c["balance"] for c in balance
                      if c["account"] == "2120_Iris_Claimable_Pool"
                      and c["asset"].lower().startswith("0xa0b86991")), "0")
    if pool_usdc.lstrip("-") == "71098930":
        raise SystemExit(
            "pod_entries still holds the pre-V6 2120 split (USDC 71 098 930): "
            "replay the history first, then re-run this export")

    doc = dict(meta)
    doc["pods"] = pods
    doc["trialBalance"] = balance
    doc["ledgerPhase"] = "after-v6"
    doc["source"] = (
        "pods: psql (chain_id=1). trialBalance: ledger rebuilt after V6 "
        "(internal/analytics/testdata/trial_balance_v6.json, 'after') — the "
        "fee-recipient share moved from 2120 to 2150; regenerate only after "
        "the indexer has replayed the history."
    )
    json.dump(doc, sys.stdout, indent=1, sort_keys=True)
    sys.stdout.write("\n")


if __name__ == "__main__":
    main()
