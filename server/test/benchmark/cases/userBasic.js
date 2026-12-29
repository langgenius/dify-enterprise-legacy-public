import {createWorkflow, createWorkflowPayload} from '../tests/createWorkflow.js';
import {deleteWorkflow} from '../tests/deleteWorkflow.js';
import {login} from '../tests/login.js';
import {getUserInfo} from '../tests/getUserInfo.js';

export function caseUserBasic(apiUrl = "", consoleUrl = "", account) {
  // login
  const { email, password } = account;
  const loggedInAccount = login(consoleUrl, email, password);
  if (!loggedInAccount) {
    console.error(`Failed to log in user: ${email}`);
    return;
  }

  // get user info
  const userInfoUrl = `${consoleUrl}/account/profile`;
  // console.log(`Getting user info for: ${email}`)
  const userInfoResponse = getUserInfo(userInfoUrl, loggedInAccount.getAccessToken());
  if (userInfoResponse && userInfoResponse.status === 200) {
    // console.log(`Successfully retrieved user info for: ${email}`);
  } else {
    console.error(`Failed to get user info for: ${email}`);
  }

  // create workflow
  var workflowID = createWorkflow(
    consoleUrl,
    createWorkflowPayload(),
    loggedInAccount.getAccessToken()
  );
  if (!workflowID || workflowID.length === 0) {
    console.error("Failed to create workflow");
    return;
  }

  deleteWorkflow(consoleUrl, workflowID, loggedInAccount.getAccessToken());
}
