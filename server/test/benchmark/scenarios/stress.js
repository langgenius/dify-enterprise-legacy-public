import {SharedArray} from 'k6/data';
import {caseUploadFile} from "../cases/uploadFile.js"

const configFile = __ENV.CONFIG || '../config/default.json';
const config = JSON.parse(open(configFile));
const accounts = new SharedArray('accounts', function () {
    return config.accounts;
});;

export const options = {
	insecureSkipTLSVerify: true,
    stages: [
	{ duration: '10m', target: 200 }, 
	{ duration: '30m', target: 200 }, 
	{ duration: '5m', target: 0 }, 
    ],
};

export default function () {
    const account = accounts[__ITER % accounts.length];
    // caseUserBasic(config.apiUrl, config.consoleUrl, account);
    // caseWorkflowVisit(config.apiUrl, config.workflowTokens);
    // caseEnterpriseMembersList(config.enterpriseUrl, config.enterpriseAccounts)
    caseUploadFile(config.apiUrl, config.uploadWorkflowTokens)
}
