import {SharedArray} from 'k6/data';
import {caseWorkflowVisit} from '../cases/appVisit.js';
import {caseUserBasic} from '../cases/userBasic.js';
import {caseUploadFile} from "../cases/uploadFile.js"
import {caseEnterpriseMembersList} from '../cases/enterpriseBasic.js';

const configFile = __ENV.CONFIG || '../config/default.json';
const config = JSON.parse(open(configFile));
const accounts = new SharedArray('accounts', function () {
    return config.accounts;
});

export const options = {
    insecureSkipTLSVerify: true,
    iterations: 2,
    vus: 2,
};

export default function () {
    const account = accounts[__ITER % accounts.length];
    caseUserBasic(config.apiUrl, config.consoleUrl, account);
    caseWorkflowVisit(config.apiUrl, config.workflowTokens);
    caseEnterpriseMembersList(config.enterpriseUrl, config.enterpriseAccounts)
    caseUploadFile(config.apiUrl, config.uploadWorkflowTokens)
}

