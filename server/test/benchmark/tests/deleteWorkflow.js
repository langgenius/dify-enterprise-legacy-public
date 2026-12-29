import { check } from 'k6';
import http from 'k6/http';

export function deleteWorkflow(urlPrefix, workflowID, jwtToken = "") {
  const url = `${urlPrefix}/apps/${workflowID}`;
  const params = {
    headers: {
      'Content-Type': 'application/json',
      'Authorization': 'Bearer ' + jwtToken
    }
  };
  const res = http.del(url, null, params);
  check(res, {
    'delete workflow is status 204': (r) => r.status === 204,
  });
}
