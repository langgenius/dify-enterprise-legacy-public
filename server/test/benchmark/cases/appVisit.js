import { executeWorkflow } from '../tests/executeWorkflow.js';

export function caseWorkflowVisit(apiUrl="", tokens = []) {
    const payload = JSON.stringify({
        "inputs": {},
        "response_mode": "streaming",
        "user": "dify-benchmark"
    });

    for (let i = 0; i < tokens.length; i++) {
        executeWorkflow(
	    apiUrl, payload, tokens[i]);
    }
}
