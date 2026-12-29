import {getEnterpriseMembers} from '../tests/enterpriseMember.js'
import {enterpriseLogin} from '../tests/enterpriseLogin.js'

export function caseEnterpriseMembersList(enterpriseUrl = "", enterpriseAccounts = []) {
    for (let i = 0; i < enterpriseAccounts.length; i++) {
        const account = enterpriseAccounts[i];
        // console.log(`[caseEnterpriseMembersList] Processing account ${i + 1}/${enterpriseAccounts.length}: ${account.email}`);
        
        // Step 1: Login to get token
        const token = enterpriseLogin(enterpriseUrl, account.email, account.password);
        
        if (token) {
            // Step 2: Use token to get enterprise members
            const membersUrl = `${enterpriseUrl}/v1/dashboard/api/members?pageNumber=1&resultsPerPage=10`;
            getEnterpriseMembers(membersUrl, token);
        } else {
            console.log(`[caseEnterpriseMembersList] Failed to get token for ${account.email}, skipping members request`);
        }
    }
}