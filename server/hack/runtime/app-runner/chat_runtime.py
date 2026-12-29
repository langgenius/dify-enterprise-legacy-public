from __future__ import annotations

import json
import logging
from collections.abc import Mapping, Sequence
from dataclasses import dataclass
from typing import Any

from graphon.file.file_manager import to_prompt_message_content
from graphon.model_runtime.entities.message_entities import (
    AssistantPromptMessage,
    ImagePromptMessageContent,
    PromptMessage,
    PromptMessageContentUnionTypes,
    TextPromptMessageContent,
    UserPromptMessage,
)
from graphon.model_runtime.memory import DEFAULT_MEMORY_MAX_TOKEN_LIMIT
from graphon.runtime.variable_pool import VariablePool
from graphon.variables.factory import build_segment, build_segment_with_type
from graphon.variables.types import SegmentType

from file_runtime import TRANSFER_BY_KIND, RunFileReferenceFactory
from frames import ProtocolContractError

logger = logging.getLogger(__name__)

CONVERSATION_VARIABLE_NODE_ID = "conversation"

# V1 prunes history by characters instead of model tokens: the worker holds no
# tokenizer for the model a node will pick. Four characters per token is the
# usual English ratio and errs towards keeping less history, never more.
_CHARS_PER_TOKEN = 4


@dataclass(frozen=True, slots=True)
class ChatHistoryTurn:
    query: str
    answer: str
    user_files: tuple[Mapping[str, Any], ...] = ()
    assistant_files: tuple[Mapping[str, Any], ...] = ()


@dataclass(frozen=True, slots=True)
class ChatVariable:
    name: str
    value_type: str
    data: str


@dataclass(frozen=True, slots=True)
class ChatTurn:
    conversation_id: str
    message_id: str
    query: str
    dialogue_count: int
    history: tuple[ChatHistoryTurn, ...]
    variables: tuple[ChatVariable, ...]


def parse_chat_turn(chat: Mapping[str, Any] | None) -> ChatTurn | None:
    if not chat:
        return None
    message_id = str(chat.get("message_id", "") or "")
    if not message_id:
        # The message id is what the response converter reads to pick the chat
        # profile, so an empty one would answer a chat turn in workflow frames.
        raise ProtocolContractError("frame carries a chat turn without message_id")
    history = tuple(
        ChatHistoryTurn(
            query=str(turn.get("query", "") or ""),
            answer=str(turn.get("answer", "") or ""),
            user_files=_turn_files(turn, assistant=False),
            assistant_files=_turn_files(turn, assistant=True),
        )
        for turn in chat.get("history") or []
        if isinstance(turn, Mapping)
    )
    variables = tuple(
        ChatVariable(
            name=str(variable.get("name", "") or ""),
            value_type=str(variable.get("value_type", "") or ""),
            data=str(variable.get("data", "") or ""),
        )
        for variable in chat.get("conversation_variables") or []
        if isinstance(variable, Mapping) and variable.get("name")
    )
    return ChatTurn(
        conversation_id=str(chat.get("conversation_id", "") or ""),
        message_id=message_id,
        query=str(chat.get("query", "") or ""),
        dialogue_count=int(chat.get("dialogue_count", 0) or 0),
        history=history,
        variables=variables,
    )


def _turn_files(
    turn: Mapping[str, Any],
    *,
    assistant: bool,
) -> tuple[Mapping[str, Any], ...]:
    # Dify counts a file with no owner as the user's, so only an explicit
    # assistant tag moves one onto the answer.
    return tuple(
        _file_descriptor(file)
        for file in turn.get("files") or []
        if isinstance(file, Mapping)
        and (file.get("belongs_to") == "assistant") is assistant
    )


def _file_descriptor(file: Mapping[str, Any]) -> Mapping[str, Any]:
    return {
        "transfer_method": TRANSFER_BY_KIND.get(str(file.get("kind", "")), ""),
        "id": str(file.get("id", "")),
        "filename": str(file.get("name", "")),
        "extension": str(file.get("extension", "")),
        "mime_type": str(file.get("mime_type", "")),
        "size": int(file.get("size", 0) or 0),
    }


def seed_conversation_variables(
    variable_pool: VariablePool,
    variables: Sequence[ChatVariable],
) -> None:
    """Overwrite the DSL's static defaults with the conversation's own values."""
    for variable in variables:
        variable_pool.add(
            (CONVERSATION_VARIABLE_NODE_ID, variable.name),
            _conversation_segment(variable),
        )


def encode_conversation_value(value: Any) -> str:
    return json.dumps(value, ensure_ascii=False)


def _conversation_segment(variable: ChatVariable) -> Any:
    value = json.loads(variable.data) if variable.data else None
    try:
        segment_type = SegmentType(variable.value_type)
    except ValueError:
        return build_segment(value)
    return build_segment_with_type(segment_type, value)


class ChatMessageMemory:
    """PromptMessageMemory over the history the control plane sent with the turn.

    The worker never reads the conversation ledger, so the window and the budget
    apply to what already arrived in the run frame.
    """

    def __init__(
        self,
        history: Sequence[ChatHistoryTurn],
        files: RunFileReferenceFactory | None = None,
    ) -> None:
        self._history = tuple(turn for turn in history if turn.query or turn.answer)
        self._files = files

    def get_history_prompt_messages(
        self,
        max_token_limit: int = DEFAULT_MEMORY_MAX_TOKEN_LIMIT,
        message_limit: int | None = None,
    ) -> Sequence[PromptMessage]:
        turns = self._history
        if message_limit is not None and message_limit > 0:
            # A window of N messages leaves N-1 for answered turns, because
            # dify spends one of them on the turn still in flight.
            window = message_limit - 1
            turns = turns[-window:] if window > 0 else ()
        messages: list[PromptMessage] = []
        for turn in turns:
            messages.append(
                UserPromptMessage(content=self._content(turn.query, turn.user_files))
            )
            messages.append(
                AssistantPromptMessage(
                    content=self._content(turn.answer, turn.assistant_files)
                )
            )
        return _within_budget(messages, max_token_limit * _CHARS_PER_TOKEN)

    def _content(
        self,
        text: str,
        files: Sequence[Mapping[str, Any]],
    ) -> str | list[PromptMessageContentUnionTypes]:
        parts = [part for part in map(self._file_part, files) if part is not None]
        if not parts:
            return text
        # Dify sends every file of a turn ahead of the text it came with.
        return [*parts, TextPromptMessageContent(data=text)]

    def _file_part(
        self,
        descriptor: Mapping[str, Any],
    ) -> PromptMessageContentUnionTypes | None:
        if self._files is None:
            return None
        try:
            return to_prompt_message_content(
                self._files.build_from_mapping(mapping=descriptor),
                # Dify replays an advanced-chat app's images at high detail
                # whatever the node's own vision setting says: it resolves them
                # against the app's file_upload config, which carries no detail.
                image_detail_config=ImagePromptMessageContent.DETAIL.HIGH,
            )
        except Exception:
            # A file the history mentions but Dify can no longer serve shortens
            # the replayed turn. Dify raises here instead, which fails a turn it
            # could still answer.
            logger.warning("dropped a history file from the prompt", exc_info=True)
            return None


def _within_budget(
    messages: Sequence[PromptMessage],
    budget: int,
) -> Sequence[PromptMessage]:
    """Drop the oldest messages until the budget holds, one at a time.

    Mirrors dify's pruning, which pops single messages rather than whole turns
    and stops with one message left even when that one busts the budget on its
    own; the survivor is as often an assistant answer as a question.
    """
    costs = [_text_cost(message) for message in messages]
    spent = sum(costs)
    first = 0
    while first < len(messages) - 1 and spent > budget:
        spent -= costs[first]
        first += 1
    return messages[first:]


def _text_cost(message: PromptMessage) -> int:
    """Price a message by its text alone.

    A replayed file costs real model tokens in dify, which needs the model's own
    tokenizer; this budget is a character estimate and knowingly under-counts a
    turn that carried files.
    """
    content = message.content
    if isinstance(content, str):
        return len(content)
    if isinstance(content, list):
        return sum(
            len(part.data)
            for part in content
            if isinstance(part, TextPromptMessageContent)
        )
    return 0
