package server

import (
 "errors"
 "net"
 "net/http"
 "net/url"
 "os"
 "strconv"
 "strings"
)

type requestSecurity struct {
 allowedHosts map[string]struct{}
 trustedProxies []*net.IPNet
 forceHTTPS bool
 configErr error
}

func loadRequestSecurity() *requestSecurity {
 cfg:=&requestSecurity{allowedHosts:make(map[string]struct{})}
 for _,entry:=range splitCSV(os.Getenv("SUBTITLEHUB_ALLOWED_HOSTS")) {
  host,_,err:=normalizeAuthority(entry,"http")
  if err!=nil {cfg.configErr=errors.New("invalid SUBTITLEHUB_ALLOWED_HOSTS entry");return cfg}
  cfg.allowedHosts[host]=struct{}{}
 }
 for _,entry:=range splitCSV(os.Getenv("SUBTITLEHUB_TRUSTED_PROXIES")) {
  if ip:=net.ParseIP(entry);ip!=nil {
   bits:=128;if ip.To4()!=nil{bits=32}
   mask:=net.CIDRMask(bits,bits)
   cfg.trustedProxies=append(cfg.trustedProxies,&net.IPNet{IP:ip.Mask(mask),Mask:mask})
   continue
  }
  _,network,err:=net.ParseCIDR(entry)
  if err!=nil {cfg.configErr=errors.New("invalid SUBTITLEHUB_TRUSTED_PROXIES entry");return cfg}
  cfg.trustedProxies=append(cfg.trustedProxies,network)
 }
 if value:=strings.TrimSpace(os.Getenv("SUBTITLEHUB_FORCE_HTTPS"));value!="" {
  parsed,err:=strconv.ParseBool(value);if err!=nil{cfg.configErr=errors.New("invalid SUBTITLEHUB_FORCE_HTTPS value");return cfg};cfg.forceHTTPS=parsed
 }
 return cfg
}

func splitCSV(value string)[]string{
 if strings.TrimSpace(value)==""{return nil}
 parts:=strings.Split(value,",");result:=make([]string,0,len(parts))
 for _,part:=range parts{part=strings.TrimSpace(part);if part!=""{result=append(result,part)}}
 return result
}

func normalizeAuthority(authority,scheme string)(string,string,error){
 if strings.TrimSpace(authority)==""||strings.ContainsAny(authority,"\r\n\t /\\@?#"){return "","",errors.New("invalid host authority")}
 parsed,err:=url.Parse("//"+authority);if err!=nil||parsed.Host==""||parsed.User!=nil||parsed.Path!=""{return "","",errors.New("invalid host authority")}
 host:=strings.ToLower(strings.TrimSuffix(parsed.Hostname(),"."))
 if host==""||!validHostName(host){return "","",errors.New("invalid host name")}
 port:=parsed.Port()
 if port==""{if scheme=="https"{port="443"}else{port="80"}}
 number,err:=strconv.Atoi(port);if err!=nil||number<1||number>65535{return "","",errors.New("invalid host port")}
 return host,net.JoinHostPort(host,port),nil
}

func validHostName(host string)bool{
 if net.ParseIP(host)!=nil{return true}
 if len(host)>253{return false}
 for _,label:=range strings.Split(host,".") {
  if len(label)==0||len(label)>63||label[0]=='-'||label[len(label)-1]=='-'{return false}
  for _,r:=range label{if !(r>='a'&&r<='z')&&!(r>='0'&&r<='9')&&r!='-'{return false}}
 }
 return true
}

func (cfg *requestSecurity) remoteIP(r *http.Request)net.IP{
 host:=r.RemoteAddr
 if parsed,_,err:=net.SplitHostPort(host);err==nil{host=parsed}
 return net.ParseIP(strings.Trim(host,"[]"))
}
func (cfg *requestSecurity) trustedProxy(r *http.Request)bool{
 ip:=cfg.remoteIP(r);if ip==nil{return false}
 for _,network:=range cfg.trustedProxies{if network.Contains(ip){return true}}
 return false
}
func (cfg *requestSecurity) rawAuthority(r *http.Request)(string,error){
 authority:=r.Host
 if cfg.trustedProxy(r) {
  forwarded:=strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
  if forwarded!="" {
   if strings.Contains(forwarded,","){return "",errors.New("ambiguous forwarded host")}
   authority=forwarded
  }
 }
 return authority,nil
}
func (cfg *requestSecurity) authority(r *http.Request)(string,string,error){
 authority,err:=cfg.rawAuthority(r);if err!=nil{return "","",err}
 scheme:="http";if cfg.isHTTPS(r){scheme="https"}
 return normalizeAuthority(authority,scheme)
}
func (cfg *requestSecurity) isHTTPS(r *http.Request)bool{
 if r.TLS!=nil{return true}
 if !cfg.trustedProxy(r){return false}
 forwarded:=strings.TrimSpace(r.Header.Get("X-Forwarded-Proto"))
 if strings.Contains(forwarded,","){return false}
 return strings.EqualFold(forwarded,"https")
}
func (cfg *requestSecurity) hostAllowed(host string)bool{
 if len(cfg.allowedHosts)>0{_,ok:=cfg.allowedHosts[host];return ok}
 if strings.EqualFold(host,"localhost")||!strings.Contains(host,".")||strings.HasSuffix(host,".local")||strings.HasSuffix(host,".lan")||strings.HasSuffix(host,".home"){return true}
 ip:=net.ParseIP(host)
 return ip!=nil&&(ip.IsPrivate()||ip.IsLoopback())
}
func (cfg *requestSecurity) originMatches(r *http.Request,authority string,secure bool)bool{
 origin:=strings.TrimSpace(r.Header.Get("Origin"))
 if origin==""{return false}
 parsed,err:=url.Parse(origin);if err!=nil||parsed.User!=nil||parsed.Opaque!=""||parsed.RawQuery!=""||parsed.Fragment!=""||(parsed.Path!=""&&parsed.Path!="/"){return false}
 scheme:="http";if secure{scheme="https"}
 if !strings.EqualFold(parsed.Scheme,scheme){return false}
 _,originAuthority,err:=normalizeAuthority(parsed.Host,scheme)
 if err!=nil{return false}
 _,requestAuthority,err:=normalizeAuthority(authority,scheme)
 return err==nil&&originAuthority==requestAuthority
}

func (s *Server) isHTTPS(r *http.Request)bool{
 if s.security==nil{return r.TLS!=nil}
 return s.security.isHTTPS(r)
}

func (s *Server) requestSecurityMiddleware(next http.Handler)http.Handler{
 cfg:=s.security
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if cfg==nil||cfg.configErr!=nil{writeAPIError(w,http.StatusServiceUnavailable,errors.New("request security configuration unavailable"));return}
  host,authority,err:=cfg.authority(r)
  if err!=nil{writeAPIError(w,http.StatusBadRequest,errors.New("invalid request host"));return}
  if !cfg.hostAllowed(host){writeAPIError(w,http.StatusMisdirectedRequest,errors.New("request host is not allowed"));return}
  secure:=cfg.isHTTPS(r)
  if cfg.forceHTTPS&&!secure&&r.URL.Path!="/healthz" {
   if r.Method==http.MethodGet||r.Method==http.MethodHead{
    rawHost,hostErr:=cfg.rawAuthority(r)
    if hostErr!=nil{writeAPIError(w,http.StatusBadRequest,errors.New("invalid forwarded host"));return}
    _,httpsAuthority,hostErr:=normalizeAuthority(rawHost,"https")
    if hostErr!=nil{writeAPIError(w,http.StatusBadRequest,errors.New("invalid forwarded host"));return}
    httpsAuthority=strings.TrimSuffix(httpsAuthority,":443")
    target:=url.URL{Scheme:"https",Host:httpsAuthority,Path:r.URL.Path,RawQuery:r.URL.RawQuery}
    http.Redirect(w,r,target.String(),http.StatusPermanentRedirect);return
   }
   writeAPIError(w,http.StatusUpgradeRequired,errors.New("HTTPS is required"));return
  }
  if strings.HasPrefix(r.URL.Path,"/api/")&&isUnsafeMethod(r.Method)&&!cfg.originMatches(r,authority,secure){
   writeAPIError(w,http.StatusForbidden,errors.New("request origin rejected"));return
  }
  next.ServeHTTP(w,r)
 })
}

func isUnsafeMethod(method string)bool{
 return method!=http.MethodGet&&method!=http.MethodHead&&method!=http.MethodOptions
}
