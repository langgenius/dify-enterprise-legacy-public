import http from 'k6/http';
import {check} from 'k6';


export function executeWorkflow(urlPrefix, payload = {}, token="" ) {
    const params = {
        headers: {
            'Content-Type': 'application/json',
            'Authorization': 'Bearer ' + token
        }
    };
    const url = `${urlPrefix}/workflows/run`;
    const res = http.post(url, payload, params);
    check(res, {
	'executeWorkflow is status 200': (r) => r.status === 200,
    });
}

export function workflowLogs(url, payload = {}, token="" ) {

}
