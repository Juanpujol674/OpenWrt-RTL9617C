'use strict';
'require view';
'require form';
'require fs';
'require poll';
'require rpc';

var prepare = rpc.declare({
	object: 'tyvoice', method: 'prepare',
	params: [ 'settings', 'password', 'secret' ],
	expect: { '': {} }
});

var labels = {
	STARTING: '正在连接语音网络', REGISTERING: '注册中', REGISTERED: '已注册，待机',
	RINGING: '来电振铃', PICKUP: '接听中', OFF_HOOK: '已摘机', CONNECTED: '通话中',
	H248_ACTIVE: '请先关闭 H.248', CHECK_HOOK_OR_MODE: '请挂机并检查自动模式',
	LINE_BUSY: '电话口被占用', VLAN_ALREADY_IN_USE: '语音 VLAN 已占用，请检查已有连接',
	NO_DHCP: '语音网络取址失败', NO_DNS: '语音 DNS 无响应，请检查服务器和 DNS',
	RECONNECTING: '语音网络中断，稍后重连', STOPPED: '已停止',
	INVALID_FIELDS: '请检查号码、鉴权账号和密码格式', BAD_SERVER: '服务器或域名格式无效，请勿填写协议前缀或端口',
	BAD_PORT: '请检查注册、代理和本地端口', BAD_VLAN: 'VLAN ID 必须为 1 至 4094',
	BAD_DEVICE: '请输入有效的语音设备名，不能使用 br-lan 或 lo',
	BAD_STATIC: '请填写带前缀的 IPv4 地址和同网段的网关',
	BAD_DNS: '请检查 DNS。静态地址使用域名时需要填写 DNS',
	BAD_OPTIONS: '请检查编解码和注册有效期', RESET_PASSWORD: '首次使用、更换线路或密钥丢失后，请重新输入密码',
	FIREWALL_ERROR: '语音防火墙设置失败', UNCONFIRMED_PROXY: '未解析到可信的 IPv4 服务器地址'
};

return view.extend({
	render: function() {
		var m = new form.Map('tyvoice', 'RJ11 SIP · V0.2',
			'单路模拟电话，使用 SIP / UDP 和 IPv4。请先关闭占用电话口的 H.248 并保持挂机。' +
			'仅在可信管理连接上输入凭据。注册可能替换其他终端，通话可能计费，请保留其他紧急呼叫途径。');
		var s = m.section(form.NamedSection, 'main', 'sip');
		s.addremove = false;
		s.tab('account', '线路与鉴权');
		s.tab('network', '语音网络');
		s.tab('media', '注册与语音');

		var fields = {};
		function field(tab, type, key, title, note, def, deps) {
			var o = s.taboption(tab, type, key, title, note || '');
			fields[key] = o;
			o.retain = true;
			if (def != null) {
				o.default = def;
				o.rmempty = false;
			}
			if (deps) o.depends(deps);
			return o;
		}
		var custom = { profile: 'custom' };
		var o = field('account', form.Flag, 'enabled', '启用并随系统启动', '', '0');
		o = field('account', form.ListValue, 'profile', '线路模板',
			'深圳预设使用 pon0、VLAN 46 和运营商 DHCP。其他线路请选择自定义。', 'sz');
		o.value('sz', '深圳电信 IMS');
		o.value('custom', '自定义 SIP');
		o = field('account', form.Value, 'number', '固话号码 / SIP 用户名',
			'深圳预设填 0755 加 8 位号码。自定义填 SIP 用户部分，不含 @域名。');
		o.validate = function(id, v) {
			if (!v && fields.enabled.formvalue(id) !== '1') return true;
			return fields.profile.formvalue(id) === 'sz'
				? (/^0755[0-9]{8}$/.test(v) || '请输入含 0755 的 12 位号码')
				: (/^[+a-zA-Z0-9_.*~-]{1,64}$/.test(v) || '请检查 SIP 用户名格式');
		};
		field('account', form.Value, 'auth', '鉴权账号',
			'按运营商提供的完整格式填写，可含 @域名。留空使用上面的号码。', null, custom);
		field('account', form.Value, 'registrar', '注册服务器',
			'IPv4 或主机名，不含 sip: 和端口。', null, custom);
		field('account', form.Value, 'reg_port', '注册端口', '', '5060', custom).datatype = 'range(1,65535)';
		field('account', form.Value, 'domain', 'SIP 域名',
			'用于主被叫身份，留空使用注册服务器。', null, custom);
		field('account', form.Value, 'proxy', '出站代理',
			'留空直接连接注册服务器。填写后注册和呼叫均经该代理。', null, custom);
		field('account', form.Value, 'proxy_port', '代理端口', '', '5060', custom).datatype = 'range(1,65535)';
		o = field('account', form.Value, '_newpass', '鉴权密码',
			'留空保留已加密的密码。更换账号、服务器或网络参数后需重填。深圳预设为 8 位数字。');
		o.password = true;
		o.autocomplete = 'new-password';
		// Never save even a temporary plaintext value through uci.set.
		o.cfgvalue = function() { return ''; };
		o.parse = function() { return Promise.resolve(); };
		o = field('account', form.Flag, '_forget', '清除已保存的密码', '停用并勾选此项后保存。', '0', { enabled: '0' });
		o.parse = function() { return Promise.resolve(); };

		o = field('network', form.ListValue, 'link', '接入方式',
			'仅使用专用语音链路。已有设备方式创建独立 MAC 子接口，需要上游允许额外终端。', 'vlan', custom);
		o.value('vlan', '新建语音 VLAN');
		o.value('macvlan', '已有语音设备（不再打标签）');
		field('network', form.Value, 'parent', '底层网络设备',
			'填写 Linux 设备名，例如 pon0 或已打标签的语音设备。请勿填写家庭 LAN。', 'pon0', custom);
		field('network', form.Value, 'vlan', '语音 VLAN ID', '请按运营商提供的参数填写。', null,
			{ profile: 'custom', link: 'vlan' }).datatype = 'range(1,4094)';
		o = field('network', form.ListValue, 'method', '取址方式', '', 'dhcp', custom);
		o.value('dhcp', 'DHCP');
		o.value('static', '静态 IPv4');
		var fixed = { profile: 'custom', method: 'static' };
		field('network', form.Value, 'address', 'IPv4 地址 / 前缀', '例如 192.0.2.10/24', null, fixed);
		field('network', form.Value, 'gateway', '语音网关', '', null, fixed).datatype = 'ip4addr("nomask")';
		field('network', form.Value, 'dns', '语音 DNS', '留空使用 DHCP 下发的 DNS。', null, custom).datatype = 'ip4addr("nomask")';
		field('media', form.Value, 'local_port', '本地 SIP 端口', '', '5060', custom).datatype = 'range(1024,65535)';
		field('media', form.Value, 'expires', '注册有效期（秒）', '60 至 86400 秒，实际以服务器响应为准。', '3600').datatype = 'range(60,86400)';
		field('media', form.Flag, 'reconnect', '网络中断后自动重连', '注册被拒绝时请检查线路参数。', '1');
		o = field('media', form.ListValue, 'codec', '语音编码', '', 'both');
		o.value('both', 'G.711 A 律优先，兼容 μ 律');
		o.value('alaw', '仅 G.711 A 律');
		o.value('ulaw', '仅 G.711 μ 律');

		var parse = m.parse.bind(m);
		m.parse = function() {
			var values = {};
			Object.keys(fields).forEach(function(k) {
				if (k[0] !== '_') values[k] = fields[k].formvalue('main') || '';
			});
			var password = fields._newpass.formvalue('main') || '';
			var forget = fields._forget.formvalue('main') === '1' && values.enabled === '0';
			var saved = m.data.get('tyvoice', 'main', 'secret') || '';
			return parse().then(function() {
				if (forget) {
					m.data.unset('tyvoice', 'main', 'secret');
					m.data.unset('tyvoice', 'main', 'password');
					return;
				}
				if (!password && values.enabled !== '1') return;
				return prepare(JSON.stringify(values), password, saved).then(function(reply) {
					if (!reply.secret || !/^v2\.[a-zA-Z0-9_-]+$/.test(reply.secret))
						throw new Error(labels[reply.error] || '无法保存凭据，请检查线路设置与 rpcd 服务。');
					m.data.set('tyvoice', 'main', 'secret', reply.secret);
					m.data.unset('tyvoice', 'main', 'password');
				});
			});
		};

		var status = E('strong', {}, ['读取中']);
		function refresh() {
			return L.resolveDefault(fs.read('/var/run/tyvoice.state'), '').then(function(v) {
				var key = (v || '').trim();
				status.textContent = labels[key] || key || '未运行';
			});
		}
		poll.add(refresh, 5);
		return Promise.all([m.render(), refresh()]).then(function(result) {
			return E('div', {}, [E('p', {}, ['当前状态　', status]), result[0]]);
		});
	}
});
