import http from 'k6/http';
import {check} from 'k6';


export function getUserInfo(url, token = "") {
    const params = {
        headers: {
            'Accept': '*/*',
            'Content-Type': 'application/json',
            'Authorization': 'Bearer ' + token
        }
    };
    const res = http.get(url, params);
    
    // console.log(`[getUserInfo] Response status: ${res.status}`);
    // console.log(`[getUserInfo] Response body: ${res.body}`);
    
    check(res, {
        'getUserInfo is status 200': (r) => r.status === 200,
    });
    
    return res;
}


// export default function () {
//     const url = "https://cloud.dify.ai/console/api/account/profile"
//     const token = "your-token"
//     getUserInfo(url, token)
// }