import { check } from 'k6';
import http from 'k6/http';

export function createWorkflowPayload(
  name = "",
  description = "",
  icon = "🤖",
  icon_background = "#FFEAD5",
  icon_type = "emoji",
) {
  if (!name || name.length === 0) {
    name = `Workflow-${Math.random().toString(36).substring(2, 8)}`;
  }
  return {
    name: name,
    description: description,
    mode: "workflow",
    icon: icon,
    icon_background: icon_background,
    icon_type: icon_type
  };
}

export function createWorkflow(urlPrefix, payload = {}, jwtToken = "") {
  const url = `${urlPrefix}/apps`;
  const params = {
    headers: {
      'Content-Type': 'application/json',
      'Authorization': 'Bearer ' + jwtToken
    }
  };
  const res = http.post(url, JSON.stringify(payload), params);
  const responseBody = res.json();
  const ok = check(res, {
    'create workflow is status 201': (r) => r.status === 201,
    'create workflow is mode aligned': (r) => responseBody.mode === 'workflow',
    'create workflow is name aligned': (r) => responseBody.name === payload.name,
    'create workflow is id valid': (r) => responseBody.id && responseBody.id.length > 0,
  });
  if (!ok) {
    throw new Error(`Failed to create workflow: ${res.status} - ${res.status_text}`);
  }
  return responseBody.id || "";
};

export const importWorkflow = (urlPrefix, yamlStr, jwtToken = "") => {
  const url = `${urlPrefix}/apps/imports`;
  const params = {
    headers: {
      'Content-Type': 'application/x-yaml',
      'Authorization': 'Bearer ' + jwtToken
    }
  };
  const payload = {
    mode: "yaml-content",
    yaml_content: yamlStr
  };

  const res = http.post(url, payload, params);
  const responseBody = res.json();
  const ok = check(res, {
    'import workflow is status 201': (r) => r.status === 201,
    'import workflow is app_id valid': (r) => responseBody.app_id && responseBody.app_id.length > 0,
    'import workflow is status completed': (r) => responseBody.status === 'completed',
  });
  if (!ok) {
    throw new Error(`Failed to import workflow: ${res.status} - ${res.status_text}`);
  }
  return responseBody.app_id || "";
};
