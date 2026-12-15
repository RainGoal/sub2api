import overview from './overview'
import channels from './channels'
import accounts from './accounts'
import resources from './resources'
import ops from './ops'
import settings from './settings'
import audit from './audit'
import promptAudit from './promptAudit'
import plugins from './plugins'
import upstreamBalances from './upstreamBalances'
import requestAudit from './requestAudit'
import videoTasks from './videoTasks'
import videoTaskReviews from './videoTaskReviews'
import claudePool from './claudePool'
import invoices from './invoices'
import coupons from './coupons'
import iqTests from './iqTests'
import timeoutIsolation from './timeoutIsolation'

export default {
  ...overview,
  ...channels,
  ...accounts,
  ...resources,
  ...ops,
  ...settings,
  ...audit,
  ...promptAudit,
  ...plugins,
  ...upstreamBalances,
  ...requestAudit,
  ...videoTasks,
  ...videoTaskReviews,
  ...claudePool,
  ...invoices,
  ...coupons,
  ...iqTests,
  ...timeoutIsolation,
}
