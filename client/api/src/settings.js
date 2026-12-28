// Modified from PufferPanel to support Windows, see github.com/loumox85/pufferpanel-for-windows
export class SettingsApi {
  _api = null

  constructor(api) {
    this._api = api
  }

  async get(key) {
    const res = await this._api.get(`/api/settings/${key}`)
    return res.data.value
  }

  async set(data) {
    const res = await this._api.post('/api/settings', data)
    return res.data.value
  }

  async getUserSettings() {
    const res = await this._api.get('/api/userSettings/')
    const map = {}
    res.data.map(e => {
      map[e.key] = e.value
    })
    return map
  }

  async setUserSetting(key, value) {
    await this._api.put(`/api/userSettings/${key}`, { value })
    return true
  }

  async sendTestEmail() {
    await this._api.post(`/api/settings/test/email`)
    return true
  }
  // quiet gives null instead of showing an error, which is useful while the panel restarts
  // refresh looks for a new version now, instead of using an answer from the last hour
  async getUpdate(quiet = false, refresh = false) {
    const options = quiet ? { onError: () => ({ data: null }) } : {}
    const res = await this._api.get('/api/update', refresh ? { refresh } : {}, {}, options)
    return res.data
  }

  async startUpdate() {
    await this._api.post('/api/update')
    return true
  }
}
