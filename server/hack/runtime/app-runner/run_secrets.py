from __future__ import annotations

from collections.abc import Hashable, Iterable
from dataclasses import dataclass
from typing import Annotated, Any, Literal

from pydantic import BaseModel, ConfigDict, Field, ValidationError, model_validator

CredentialCategory = Literal["model", "tool"]
NonEmptyStr = Annotated[str, Field(min_length=1)]


class _Frame(BaseModel):
    model_config = ConfigDict(extra="forbid", frozen=True)


class CredentialSlot(_Frame):
    provider_id: NonEmptyStr
    category: CredentialCategory


class EnvironmentVariable(_Frame):
    # A variable belongs to the workflow that declared it: the deployed workflow
    # leaves template_id empty, while a workflow reached through a workflow tool
    # node names the template its value was frozen from.
    template_id: str = ""
    key: NonEmptyStr
    value: str
    value_type: Literal["string", "number", "llm"]
    plugin_unique_identifier: NonEmptyStr | None = None

    @model_validator(mode="after")
    def _validate_plugin_dependency(self) -> EnvironmentVariable:
        if self.value_type != "llm" and self.plugin_unique_identifier is not None:
            raise ValueError("plugin_unique_identifier is only valid for llm values")
        return self


class TemplateEnvKey(_Frame):
    template_id: NonEmptyStr
    key: NonEmptyStr


class TemplateSecretEnv(_Frame):
    template_id: NonEmptyStr
    key: NonEmptyStr
    value: str


class LoadPlan(_Frame):
    model_config = ConfigDict(populate_by_name=True)

    credential_slots: list[CredentialSlot]
    environment_variables: list[EnvironmentVariable] = Field(alias="env_vars")
    secret_env_names: list[NonEmptyStr]
    template_secret_env_names: list[TemplateEnvKey]

    @model_validator(mode="after")
    def _reject_ambiguous_closure(self) -> LoadPlan:
        if (slot := _first_duplicate(self.credential_slots)) is not None:
            msg = (
                "duplicate load plan credential slot "
                f"{slot.provider_id}/{slot.category}"
            )
            raise ValueError(msg)
        secrets = [("", name) for name in self.secret_env_names] + [
            (name.template_id, name.key) for name in self.template_secret_env_names
        ]
        if (secret := _first_duplicate(secrets)) is not None:
            msg = f"duplicate load plan secret environment {secret[1]}"
            raise ValueError(msg)
        keys = [
            (variable.template_id, variable.key)
            for variable in self.environment_variables
        ]
        if (repeated := _first_duplicate(keys)) is not None:
            msg = f"duplicate load plan environment {repeated[1]}"
            raise ValueError(msg)
        if set(secrets) & set(keys):
            msg = "load plan environment keys overlap"
            raise ValueError(msg)
        return self


class RunCredential(_Frame):
    provider_id: NonEmptyStr
    category: CredentialCategory
    payload: dict[str, Any]

    @property
    def slot(self) -> CredentialSlot:
        return CredentialSlot(provider_id=self.provider_id, category=self.category)


class RunSecrets(_Frame):
    credentials: list[RunCredential]
    secret_env: dict[str, str]
    template_secret_env: list[TemplateSecretEnv]


@dataclass(frozen=True, slots=True)
class RunInputs:
    credentials: dict[str, Any]
    environment_variables: list[dict[str, Any]]
    # The environment each workflow tool template runs on, by template id. A
    # called workflow reads its own values, never the caller's.
    template_environment_variables: dict[str, list[dict[str, Any]]]


def _describe(error: ValidationError, subject: str) -> ValueError:
    # Reports the location and the rule but never the offending input: the input
    # here is credential material, and this message travels to the client.
    faults = ", ".join(
        f"{'.'.join(str(part) for part in fault['loc']) or subject}: {fault['msg']}"
        for fault in error.errors()
    )
    return ValueError(f"{subject}: {faults}")


def parse_load_plan(raw: Any) -> LoadPlan:
    try:
        return LoadPlan.model_validate(raw)
    except ValidationError as error:
        raise _describe(error, "load_plan") from None


def parse_run_secrets(raw: Any, load_plan: LoadPlan) -> RunInputs:
    try:
        secrets = RunSecrets.model_validate(raw)
    except ValidationError as error:
        raise _describe(error, "run_secrets") from None

    if set(secrets.secret_env) != set(load_plan.secret_env_names):
        msg = "secret environment closure does not match load plan"
        raise ValueError(msg)
    resolved_template_secrets = {
        (secret.template_id, secret.key) for secret in secrets.template_secret_env
    }
    if resolved_template_secrets != {
        (name.template_id, name.key) for name in load_plan.template_secret_env_names
    }:
        msg = "template secret environment closure does not match load plan"
        raise ValueError(msg)

    slots = [credential.slot for credential in secrets.credentials]
    if (repeated := _first_duplicate(slots)) is not None:
        msg = f"duplicate run credential {repeated.provider_id}/{repeated.category}"
        raise ValueError(msg)
    if set(slots) != set(load_plan.credential_slots):
        msg = "credential closure does not match load plan"
        raise ValueError(msg)

    environment_variables: list[dict[str, Any]] = []
    template_environment_variables: dict[str, list[dict[str, Any]]] = {
        name.template_id: [] for name in load_plan.template_secret_env_names
    }
    for variable in load_plan.environment_variables:
        entry = variable.model_dump(exclude={"template_id"}, exclude_none=True)
        if variable.template_id:
            template_environment_variables.setdefault(variable.template_id, []).append(
                entry
            )
        else:
            environment_variables.append(entry)
    for name in load_plan.secret_env_names:
        environment_variables.append(
            {"key": name, "value": secrets.secret_env[name], "value_type": "secret"}
        )
    for secret in secrets.template_secret_env:
        template_environment_variables[secret.template_id].append(
            {"key": secret.key, "value": secret.value, "value_type": "secret"}
        )

    return RunInputs(
        credentials=_graphon_credentials(secrets.credentials),
        environment_variables=environment_variables,
        template_environment_variables=template_environment_variables,
    )


def _graphon_credentials(credentials: Iterable[RunCredential]) -> dict[str, Any]:
    model_credentials: list[dict[str, Any]] = []
    tool_credentials: list[dict[str, Any]] = []
    for credential in credentials:
        if credential.category == "model":
            # graphon names a model provider by its last path segment, so
            # langgenius/openai/openai reaches it as openai.
            provider = credential.provider_id.rsplit("/", 1)[-1]
            model_credentials.append(
                {
                    "provider": provider,
                    "vendor": provider,
                    "values": credential.payload,
                },
            )
        else:
            tool_credentials.append(
                {"provider_id": credential.provider_id, "values": credential.payload},
            )
    return {
        "model_credentials": model_credentials,
        "tool_credentials": tool_credentials,
    }


def _first_duplicate[T: Hashable](values: Iterable[T]) -> T | None:
    seen: set[T] = set()
    for value in values:
        if value in seen:
            return value
        seen.add(value)
    return None
