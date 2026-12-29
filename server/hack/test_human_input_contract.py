"""Run EE HTTP requests through the real Dify Python transport and persistence.

Requires Dify's development Python environment and PYTHONPATH pointing at its api/.
Run with the fixture plugins documented in docs/human-input-admin-delivery.md.
No deployed endpoint or database is used. Provider and dispatch are isolated by
Dify's existing api_context fixture; SQLite state belongs to this pytest run.
"""

import os
import subprocess
from datetime import datetime
from pathlib import Path
from threading import Thread

from werkzeug.serving import make_server

from configs import dify_config
from core.human_input_v2.shared import IMIdentityId, IMSyncRunId
from repositories.human_input_v2.im_identity_repository import IMIdentityObservation, OpaqueProviderPayload
from repositories.human_input_v2.sqlalchemy_im_channel_repository import DeploymentIMChannelReader
from repositories.human_input_v2.sqlalchemy_im_identity_repository import SQLAlchemyIMIdentityRepository
from tests.unit_tests.controllers.inner_api.test_human_input_v2 import _create, _seed_contact


def test_ee_http_to_dify(api_context, inner_app, monkeypatch):
    client, sessions, dispatched = api_context
    # The upstream fixture helper uses its own fixed key while arranging data.
    monkeypatch.setattr(dify_config, "INNER_API_KEY", "test-inner-key")
    contact_id = _seed_contact(sessions, "contract@example.com")
    _create(client)
    run = client.post(
        "/inner/api/enterprise/human-input/v2/sync-runs",
        headers={"X-Inner-Api-Key": "test-inner-key"},
        json={"started_by_sys_user_id": "00000000-0000-0000-0000-000000000001"},
    ).json["run"]
    with sessions.begin() as session:
        channel = DeploymentIMChannelReader(session).get()
        assert channel is not None
        SQLAlchemyIMIdentityRepository(session, channel.id).create(
            IMIdentityId("00000000-0000-0000-0000-000000000099"),
            IMIdentityObservation(
                "provider-user", "Provider Name", "contract@example.com",
                OpaqueProviderPayload({}), IMSyncRunId(run["id"]), datetime(2026, 1, 1),
            ),
        )
    monkeypatch.setattr(dify_config, "INNER_API_KEY", "inner-key")
    server = make_server("127.0.0.1", 0, inner_app)
    thread = Thread(target=server.serve_forever, daemon=True)
    thread.start()
    try:
        environment = dict(
            os.environ,
            HITL_DIFY_TEST_ENDPOINT=f"http://127.0.0.1:{server.server_port}",
            HITL_DIFY_TEST_CONTACT_ID=str(contact_id),
        )
        subprocess.run(
            ["go", "test", "-tags=integration", "./pkg/enterprise/server", "-run", "^TestHumanInputDifyIntegration$", "-count=1", "-v"],
            cwd=Path(__file__).resolve().parents[1], env=environment, check=True, timeout=180,
        )
        assert len(dispatched) == 2  # Fixture setup plus EE active-run reuse.
        monkeypatch.setattr(dify_config, "INNER_API", False)
        assert client.get(
            "/inner/api/enterprise/human-input/v2/channels", headers={"X-Inner-Api-Key": "inner-key"}
        ).status_code == 404
    finally:
        server.shutdown()
        thread.join(timeout=5)
        server.server_close()
