from __future__ import annotations

from collections.abc import Mapping, Sequence
from typing import Any

from graphon.file import FILE_MODEL_IDENTITY, File
from graphon.model_runtime.entities import (
    AssistantPromptMessage,
    AudioPromptMessageContent,
    ImagePromptMessageContent,
    LLMMode,
    PromptMessage,
    PromptMessageRole,
    TextPromptMessageContent,
)
from graphon.variables.segments import ArrayFileSegment, FileSegment
from graphon.workflow_type_encoder import WorkflowRuntimeTypeConverter

_PROMPT_FILE_EDGE_CHARS = 10
_PROMPT_FILE_ELLIPSIS = "...[TRUNCATED]..."

_RUNTIME_TYPES = WorkflowRuntimeTypeConverter()


def encode_mapping(value: Mapping[Any, Any]) -> dict[str, Any]:
    encoded = _RUNTIME_TYPES.to_json_encodable(value)
    return dict(encoded or {})


def encode_value(value: Any) -> Any:
    return _RUNTIME_TYPES.value_to_json_encodable_recursive(value)


def encode_process_data(process_data: Mapping[Any, Any]) -> dict[str, Any]:
    prompts = process_data.get("prompts")
    if not prompts:
        return encode_mapping(process_data)
    rest = {key: value for key, value in process_data.items() if key != "prompts"}
    encoded = encode_mapping(rest)
    model_mode = str(process_data.get("model_mode", LLMMode.CHAT))
    encoded["prompts"] = saved_prompts(model_mode, prompts)
    return encoded


def saved_prompts(
    model_mode: str,
    prompts: Sequence[PromptMessage],
) -> list[dict[str, Any]]:
    if model_mode != LLMMode.CHAT:
        prompt = prompts[0]
        saved_prompt: dict[str, Any] = {
            "role": "user",
            "text": prompt_text(prompt),
        }
        files = prompt_files(prompt)
        if files:
            saved_prompt["files"] = files
        return [saved_prompt]

    encoded_prompts: list[dict[str, Any]] = []
    for prompt in prompts:
        saved_prompt = {
            "role": prompt.role.value,
            "text": prompt_text(prompt),
            "files": prompt_files(prompt),
        }
        if (
            prompt.role == PromptMessageRole.ASSISTANT
            and isinstance(prompt, AssistantPromptMessage)
            and prompt.tool_calls
        ):
            saved_prompt["tool_calls"] = [
                {
                    "id": tool_call.id,
                    "type": "function",
                    "function": {
                        "name": tool_call.function.name,
                        "arguments": tool_call.function.arguments,
                    },
                }
                for tool_call in prompt.tool_calls
            ]
        encoded_prompts.append(saved_prompt)
    return encoded_prompts


def prompt_text(prompt: PromptMessage) -> str:
    if isinstance(prompt.content, str):
        return prompt.content
    return "".join(
        content.data
        for content in prompt.content or []
        if isinstance(content, TextPromptMessageContent)
    )


def prompt_files(prompt: PromptMessage) -> list[dict[str, Any]]:
    files = []
    for content in prompt.content or []:
        if isinstance(content, ImagePromptMessageContent):
            files.append(
                {
                    "type": "image",
                    "data": truncated_prompt_file(content.data),
                    "detail": content.detail.value,
                }
            )
        elif isinstance(content, AudioPromptMessageContent):
            files.append(
                {
                    "type": "audio",
                    "data": truncated_prompt_file(content.data),
                    "format": content.format,
                }
            )
    return files


def truncated_prompt_file(data: str) -> str:
    if len(data) <= 2 * _PROMPT_FILE_EDGE_CHARS:
        return data
    return (
        data[:_PROMPT_FILE_EDGE_CHARS]
        + _PROMPT_FILE_ELLIPSIS
        + data[-_PROMPT_FILE_EDGE_CHARS:]
    )


def output_files(outputs: Mapping[str, Any]) -> list[dict[str, Any]]:
    return [
        dict(file.to_dict()) if isinstance(file, File) else dict(file)
        for file in _output_file_values(outputs)
    ]


def output_file_values(outputs: Mapping[str, Any]) -> list[File]:
    """Return file values exposed by top-level workflow outputs.

    Dify treats direct files, file segments, arrays of files, and top-level file
    mappings as attachments. It deliberately does not scan arbitrary nested JSON.
    """
    return [
        file if isinstance(file, File) else File(**dict(file))
        for file in _output_file_values(outputs)
    ]


def _output_file_values(outputs: Mapping[str, Any]) -> list[File | Mapping[str, Any]]:
    files: list[File | Mapping[str, Any]] = []
    for value in outputs.values():
        if isinstance(value, FileSegment):
            files.append(value.value)
        elif isinstance(value, ArrayFileSegment):
            files.extend(value.value)
        elif isinstance(value, File):
            files.append(value)
        elif isinstance(value, list):
            files.extend(
                file for item in value if (file := file_value(item)) is not None
            )
        elif isinstance(value, Mapping):
            file = file_value(value)
            if file is not None:
                files.append(file)
    return files


_CHAT_FILE_KIND_BY_TRANSFER = {"tool_file": "tool", "local_file": "upload"}


def chat_files(files: Sequence[Mapping[str, Any]]) -> list[dict[str, Any]]:
    """Descriptors of the answer's files, for the conversation ledger.

    A file the control plane cannot name by record — a directly fetched remote
    url — is left out: the ledger stores descriptors it can later re-sign.
    """
    descriptors: list[dict[str, Any]] = []
    for value in files:
        kind = _CHAT_FILE_KIND_BY_TRANSFER.get(str(value.get("transfer_method", "")))
        record_id = str(value.get("related_id") or "")
        if kind is None or not record_id:
            continue
        descriptors.append(
            {
                "id": record_id,
                "kind": kind,
                "name": str(value.get("filename") or ""),
                "extension": str(value.get("extension") or ""),
                "mime_type": str(value.get("mime_type") or ""),
                "size": max(int(value.get("size") or 0), 0),
            }
        )
    return descriptors


def file_value(value: Any) -> File | Mapping[str, Any] | None:
    if isinstance(value, File):
        return value
    if (
        isinstance(value, Mapping)
        and value.get("dify_model_identity") == FILE_MODEL_IDENTITY
    ):
        return value
    return None
