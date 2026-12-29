import http from 'k6/http';
import {check} from 'k6';


export function getEnterpriseMembers(enterpriseUrl, enterpriseToken = "") {
    const params = {
      headers: {
        "content-type": `application/json`,
        authorization: 'Bearer ' + enterpriseToken,
      },
      cookies: {},
    };
    const res = http.get(enterpriseUrl, params);
    // console.log(`[getEnterpriseMembers] Response status: ${res.status}`);
    // console.log(`[getEnterpriseMembers] Response body: ${res.body}`);
    check(res, {
        'listEnterpriseMember is status 200': (r) => r.status === 200,
    });
}

// export default function () {
//     const url = "http://enterprise.dify.local/v1/dashboard/api/members?pageNumber=1&resultsPerPage=10"
//     const token = "your-token"
//     getEnterpriseMembers(url, token)
// }