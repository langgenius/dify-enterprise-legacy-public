from __future__ import annotations

import json
from typing import Any

import httpx
import pytest
from graphon.dsl import DslImportPlan
from graphon.dsl import inspect as inspect_dsl
from graphon.file.runtime import set_workflow_file_runtime
from graphon.model_runtime.entities.message_entities import (
    DocumentPromptMessageContent,
    ImagePromptMessageContent,
    PromptMessageRole,
    TextPromptMessageContent,
)
from graphon.runtime.variable_pool import VariablePool

from chat_runtime import (
    ChatHistoryTurn,
    ChatMessageMemory,
    parse_chat_turn,
    seed_conversation_variables,
)
from engine_factory import build_engine
from file_runtime import (
    FileGrantClient,
    OnDemandFileResolver,
    RunFileReferenceFactory,
    build_run_file_services,
)
from frames import LoadedRevision, ProtocolContractError, RunTaskRequest
from run_inputs import effective_root_inputs, run_context_from_request, system_variables
from run_secrets import LoadPlan
from workflow_file_runtime import (
    MULTIMODAL_SEND_FORMAT_ENV,
    AppRunnerWorkflowFileRuntime,
)

UPLOAD_ID = "11111111-1111-4111-8111-111111111111"
TOOL_ID = "22222222-2222-4222-8222-222222222222"

CHAT_FRAME = {
    "conversation_id": "cccccccc-cccc-4ccc-8ccc-cccccccccccc",
    "message_id": "dddddddd-dddd-4ddd-8ddd-dddddddddddd",
    "query": "how about now",
    "dialogue_count": 3,
    "history": [
        {"query": "hello", "answer": "hi"},
        {"query": "who are you", "answer": "a bot"},
    ],
    "conversation_variables": [
        {"name": "topic", "value_type": "string", "data": '"cats"'},
        {"name": "count", "value_type": "number", "data": "7"},
    ],
}


def test_run_task_frame_carries_the_chat_segment() -> None:
    request = RunTaskRequest.from_frame(
        {
            "type": "run_task",
            "request_id": "req-1",
            "data": {"payload": {}, "chat": CHAT_FRAME},
        }
    )

    chat = parse_chat_turn(request.chat)

    assert chat is not None
    assert chat.conversation_id == "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
    assert chat.message_id == "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
    assert chat.dialogue_count == 3
    assert [turn.query for turn in chat.history] == ["hello", "who are you"]
    assert [variable.name for variable in chat.variables] == ["topic", "count"]


def test_a_workflow_run_carries_no_chat_segment() -> None:
    request = RunTaskRequest.from_frame(
        {"type": "run_task", "request_id": "req-1", "data": {"payload": {}}}
    )

    assert parse_chat_turn(request.chat) is None


def test_chat_seeds_the_conversation_keys_and_drops_the_timestamp() -> None:
    request = RunTaskRequest.from_frame(
        {
            "type": "run_task",
            "request_id": "req-1",
            "data": {
                "payload": {},
                "workflow_run_id": "run-1",
                "user_id": "user-1",
                "chat": CHAT_FRAME,
            },
        }
    )
    revision = _revision()
    run_context = run_context_from_request(request, revision)

    workflow_vars = system_variables(run_context, files=[])
    chat_vars = system_variables(
        run_context, files=[], chat=parse_chat_turn(request.chat)
    )

    assert "timestamp" in workflow_vars
    assert "query" not in workflow_vars
    assert "timestamp" not in chat_vars
    assert chat_vars["query"] == "how about now"
    assert chat_vars["conversation_id"] == "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
    assert chat_vars["dialogue_count"] == 3
    assert chat_vars["user_id"] == "user-1"

    inputs = effective_root_inputs(request, revision, parse_chat_turn(request.chat))
    assert inputs["sys.query"] == "how about now"
    assert inputs["sys.conversation_id"] == CHAT_FRAME["conversation_id"]
    assert inputs["sys.dialogue_count"] == 3
    assert "sys.timestamp" not in inputs


def test_conversation_values_overwrite_the_dsl_defaults() -> None:
    pool = VariablePool()
    pool.add(("conversation", "topic"), "dogs")
    chat = parse_chat_turn(CHAT_FRAME)
    assert chat is not None

    seed_conversation_variables(pool, chat.variables)

    assert _conversation_value(pool, "topic") == "cats"
    assert _conversation_value(pool, "count") == 7


def test_engine_seeds_conversation_variables_from_the_turn() -> None:
    plan = _chat_plan()

    engine = build_engine(
        plan,
        {"slim": {}, "model_credentials": [], "code": {}},
        [],
        workflow_id="wf-1",
        run_context={},
        system_variables={},
        start_inputs={},
        file_services=build_run_file_services(None),
        chat=parse_chat_turn(CHAT_FRAME),
    )

    assert (
        _conversation_value(engine.graph_runtime_state.variable_pool, "topic") == "cats"
    )


def test_memory_pairs_history_into_alternating_messages() -> None:
    memory = ChatMessageMemory(
        [ChatHistoryTurn("hello", "hi"), ChatHistoryTurn("who are you", "a bot")]
    )

    messages = memory.get_history_prompt_messages()

    assert [message.role for message in messages] == [
        PromptMessageRole.USER,
        PromptMessageRole.ASSISTANT,
        PromptMessageRole.USER,
        PromptMessageRole.ASSISTANT,
    ]
    assert [message.content for message in messages] == [
        "hello",
        "hi",
        "who are you",
        "a bot",
    ]


def test_memory_window_spends_one_message_on_the_turn_in_flight() -> None:
    memory = ChatMessageMemory(
        [
            ChatHistoryTurn("one", "1"),
            ChatHistoryTurn("two", "2"),
            ChatHistoryTurn("three", "3"),
        ]
    )

    messages = memory.get_history_prompt_messages(message_limit=2)

    assert [message.content for message in messages] == ["three", "3"]


@pytest.mark.parametrize("message_limit", [0, 1, None])
def test_memory_window_edges(message_limit: int | None) -> None:
    memory = ChatMessageMemory([ChatHistoryTurn("one", "1")])

    messages = memory.get_history_prompt_messages(message_limit=message_limit)

    # A window of one leaves nothing for answered turns; zero and None are both
    # "unset", which replays everything that arrived.
    assert [message.content for message in messages] == (
        [] if message_limit == 1 else ["one", "1"]
    )


def test_memory_budget_drops_the_oldest_message_not_the_oldest_turn() -> None:
    memory = ChatMessageMemory(
        [ChatHistoryTurn("a" * 40, ""), ChatHistoryTurn("b" * 40, "")]
    )

    # 20 tokens buys 80 characters, so both turns fit; 10 buys 40, which is one
    # message short, and only the oldest question goes.
    assert len(memory.get_history_prompt_messages(max_token_limit=20)) == 4
    assert [
        message.content
        for message in memory.get_history_prompt_messages(max_token_limit=10)
    ] == ["", "b" * 40, ""]


def test_memory_budget_keeps_one_message_even_when_it_does_not_fit() -> None:
    memory = ChatMessageMemory([ChatHistoryTurn("q" * 10, "a" * 40)])

    messages = memory.get_history_prompt_messages(max_token_limit=1)

    # The survivor is the assistant answer: dify stops at one message without
    # caring which role it holds.
    assert [message.role for message in messages] == [PromptMessageRole.ASSISTANT]
    assert [message.content for message in messages] == ["a" * 40]


def test_memory_replays_nothing_for_an_empty_history() -> None:
    assert ChatMessageMemory([]).get_history_prompt_messages(message_limit=50) == []


def test_memory_ignores_empty_turns() -> None:
    memory = ChatMessageMemory([ChatHistoryTurn("", ""), ChatHistoryTurn("hi", "yo")])

    assert len(memory.get_history_prompt_messages()) == 2


def _conversation_value(pool: VariablePool, name: str) -> object:
    segment = pool.get(("conversation", name))
    assert segment is not None
    return segment.value


def _revision() -> LoadedRevision:
    return LoadedRevision(
        app_id="app-1",
        app_name="App One",
        environment_id="env-1",
        tenant_id="tenant-1",
        workspace_name="Workspace One",
        source_version_id="wf-1",
        source_version="1.0.0",
        deployment_id="deployment-1",
        plan=_chat_plan(),
        load_plan=LoadPlan(
            credential_slots=[],
            env_vars=[],
            secret_env_names=[],
            template_secret_env_names=[],
        ),
    )


def _chat_plan() -> DslImportPlan:
    return inspect_dsl(
        """
app:
  name: chat-app
  mode: advanced-chat
kind: app
version: 0.6.0
dependencies: []
workflow:
  conversation_variables:
    - name: topic
      value_type: string
      value: dogs
  graph:
    edges:
      - source: start
        target: answer
    nodes:
      - id: start
        data:
          type: start
      - id: answer
        data:
          type: answer
          answer: 'done'
"""
    )


def test_a_chat_segment_without_message_id_is_rejected() -> None:
    request = RunTaskRequest.from_frame(
        {
            "type": "run_task",
            "request_id": "req-1",
            "data": {"payload": {}, "chat": CHAT_FRAME | {"message_id": ""}},
        }
    )

    with pytest.raises(ProtocolContractError, match="message_id"):
        parse_chat_turn(request.chat)


def history_file(
    file_id: str,
    kind: str,
    *,
    belongs_to: str | None = "user",
    name: str = "note.pdf",
    mime_type: str = "application/pdf",
    extension: str = ".pdf",
) -> dict[str, Any]:
    file: dict[str, Any] = {
        "id": file_id,
        "kind": kind,
        "name": name,
        "size": 3,
        "extension": extension,
        "mime_type": mime_type,
    }
    if belongs_to is not None:
        file["belongs_to"] = belongs_to
    return file


def _grant_api(request: httpx.Request) -> httpx.Response:
    # The metadata comes back blank, so a replayed file can only have been built
    # out of the descriptor the frame carried.
    return httpx.Response(
        200,
        json={
            "files": [
                {
                    "id": ref["id"],
                    "ok": True,
                    "kind": ref["kind"],
                    "url": f"https://external.example/{ref['kind']}/{ref['id']}",
                    "internal_url": f"http://internal.example/{ref['kind']}/{ref['id']}",
                }
                for ref in json.loads(request.content)["files"]
            ]
        },
    )


@pytest.fixture
def files(monkeypatch: pytest.MonkeyPatch) -> RunFileReferenceFactory:
    monkeypatch.setenv(MULTIMODAL_SEND_FORMAT_ENV, "url")
    resolver = OnDemandFileResolver(
        FileGrantClient(
            "http://dify-api.example",
            "grant-token",
            http_client=httpx.Client(transport=httpx.MockTransport(_grant_api)),
        )
    )
    set_workflow_file_runtime(AppRunnerWorkflowFileRuntime(resolver))
    return RunFileReferenceFactory(resolver)


def test_history_files_take_the_side_of_the_turn_they_hung_on() -> None:
    chat = parse_chat_turn(
        CHAT_FRAME
        | {
            "history": [
                {
                    "query": "read this",
                    "answer": "here you go",
                    "files": [
                        history_file(UPLOAD_ID, "upload"),
                        history_file(TOOL_ID, "tool", belongs_to="assistant"),
                    ],
                }
            ]
        }
    )

    assert chat is not None
    turn = chat.history[0]
    assert [file["id"] for file in turn.user_files] == [UPLOAD_ID]
    assert [file["id"] for file in turn.assistant_files] == [TOOL_ID]
    assert turn.user_files[0]["transfer_method"] == "local_file"
    assert turn.assistant_files[0]["transfer_method"] == "tool_file"


def test_a_history_file_with_no_owner_is_the_users() -> None:
    chat = parse_chat_turn(
        CHAT_FRAME
        | {
            "history": [
                {
                    "query": "read this",
                    "answer": "",
                    "files": [history_file(UPLOAD_ID, "upload", belongs_to=None)],
                }
            ]
        }
    )

    assert chat is not None
    assert [file["id"] for file in chat.history[0].user_files] == [UPLOAD_ID]
    assert chat.history[0].assistant_files == ()


def test_memory_replays_files_ahead_of_the_text_they_came_with(
    files: RunFileReferenceFactory,
) -> None:
    chat = parse_chat_turn(
        CHAT_FRAME
        | {
            "history": [
                {
                    "query": "read this",
                    "answer": "here you go",
                    "files": [
                        history_file(UPLOAD_ID, "upload"),
                        history_file(
                            TOOL_ID,
                            "tool",
                            belongs_to="assistant",
                            name="chart.png",
                            mime_type="image/png",
                            extension=".png",
                        ),
                    ],
                }
            ]
        }
    )
    assert chat is not None

    question, answer = ChatMessageMemory(
        chat.history, files
    ).get_history_prompt_messages()

    assert isinstance(question.content, list)
    document, text = question.content
    assert isinstance(document, DocumentPromptMessageContent)
    assert document.url == f"https://external.example/upload/{UPLOAD_ID}"
    assert text == TextPromptMessageContent(data="read this")
    assert isinstance(answer.content, list)
    image, answer_text = answer.content
    assert isinstance(image, ImagePromptMessageContent)
    # Dify replays an advanced-chat app's images at high detail whatever the
    # node's own vision setting says.
    assert image.detail == ImagePromptMessageContent.DETAIL.HIGH
    assert answer_text == TextPromptMessageContent(data="here you go")


def test_memory_keeps_a_fileless_turn_on_plain_strings(
    files: RunFileReferenceFactory,
) -> None:
    memory = ChatMessageMemory([ChatHistoryTurn("hello", "hi")], files)

    assert [message.content for message in memory.get_history_prompt_messages()] == [
        "hello",
        "hi",
    ]


def test_memory_replays_the_text_when_no_grant_backs_the_files() -> None:
    chat = parse_chat_turn(
        CHAT_FRAME
        | {
            "history": [
                {
                    "query": "read this",
                    "answer": "here you go",
                    "files": [history_file(UPLOAD_ID, "upload")],
                }
            ]
        }
    )
    assert chat is not None

    messages = ChatMessageMemory(chat.history, None).get_history_prompt_messages()

    assert [message.content for message in messages] == ["read this", "here you go"]


def test_memory_drops_a_file_the_grant_can_no_longer_serve(
    monkeypatch: pytest.MonkeyPatch,
) -> None:
    chat = parse_chat_turn(
        CHAT_FRAME
        | {
            "history": [
                {
                    "query": "read this",
                    "answer": "",
                    "files": [history_file(UPLOAD_ID, "upload")],
                }
            ]
        }
    )
    assert chat is not None
    factory = RunFileReferenceFactory(None, unavailable_reason="grant expired")

    messages = ChatMessageMemory(chat.history, factory).get_history_prompt_messages()

    assert [message.content for message in messages] == ["read this", ""]


def test_memory_budget_prices_a_turn_with_files_by_its_text(
    files: RunFileReferenceFactory,
) -> None:
    chat = parse_chat_turn(
        CHAT_FRAME
        | {
            "history": [
                {"query": "a" * 40, "answer": ""},
                {
                    "query": "b" * 40,
                    "answer": "",
                    "files": [history_file(UPLOAD_ID, "upload")],
                },
            ]
        }
    )
    assert chat is not None
    memory = ChatMessageMemory(chat.history, files)

    # 10 tokens buys 40 characters, which the newest question spends on its text
    # alone: the file it carries costs the budget nothing.
    messages = memory.get_history_prompt_messages(max_token_limit=10)

    assert [message.role for message in messages] == [
        PromptMessageRole.ASSISTANT,
        PromptMessageRole.USER,
        PromptMessageRole.ASSISTANT,
    ]
    assert isinstance(messages[1].content, list)


def test_memory_window_counts_a_turn_with_files_like_any_other(
    files: RunFileReferenceFactory,
) -> None:
    chat = parse_chat_turn(
        CHAT_FRAME
        | {
            "history": [
                {"query": "one", "answer": "1"},
                {
                    "query": "two",
                    "answer": "2",
                    "files": [history_file(UPLOAD_ID, "upload")],
                },
            ]
        }
    )
    assert chat is not None

    messages = ChatMessageMemory(chat.history, files).get_history_prompt_messages(
        message_limit=2
    )

    assert len(messages) == 2
    assert isinstance(messages[0].content, list)
