(def jackson-version "2.15.2")
(def ^:private ring-version "1.12.2")
(def slf4j-version "docstring" "2.0.13")
(defproject example/app "1.0.0"
  :description "uses :dependencies in text"
  :managed-dependencies [[org.slf4j/slf4j-api ~slf4j-version]
                         [ring/ring-core ~ring-version]]
  :dependencies [[org.clojure/clojure "1.12.0"]
                 [org.slf4j/slf4j-api]
                 [ring/ring-core :exclusions [commons-io]]
                 [com.fasterxml.jackson.core/jackson-databind ~jackson-version]
                 [com.example/unresolved ~undefined-version]
                 [com.example/no-version-anywhere]
                 [org.clojure/test.check "1.1.1" :scope "test"]
                 [nrepl "RELEASE"]
                 #_[ignored/discarded "1.0"]
                 ;; [commented/out "1.0"]
                 ]
  :plugins [[lein-ancient "0.7.0"]]
  :profiles {:dev {:dependencies [[midje "1.10.9"]]}
             :provided {:dependencies [[javax.servlet/servlet-api "2.5"]]}
             :uberjar {:dependencies [[never/used "1.0"]]}})
