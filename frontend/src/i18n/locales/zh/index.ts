import adminAccessKeys from './adminAccessKeys'
import docsAdmin from './docsAdmin'
import mcp from './mcp'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import batchImage from './batchImage'
import admin from './admin'
import misc from './misc'
import sales from './sales'
import marketing from './marketing'

export default {
  marketing,
  docsAdmin,
  adminAccessKeys,
  mcp,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  ...batchImage,
  admin,
  sales,
  ...misc,
}
